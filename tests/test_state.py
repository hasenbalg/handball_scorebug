import json
import os
import sys
import time
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "app"))

import state as state_mod  # noqa: E402
from state import ScoreboardState, apply_update  # noqa: E402


class SuspensionGameClockTest(unittest.TestCase):
    """Suspensions must be served on the GAME clock (IHF 16:3 with 2:8)."""

    def test_suspension_advances_with_running_game_clock(self):
        s = ScoreboardState()
        s.add_suspension_home("7")  # 120s default
        s.running = True
        s.start_time = time.time() - 10
        s.update_time()
        self.assertEqual(s.elapsed_seconds, 10)
        self.assertEqual(s.home_suspensions[0].remaining, 110)

    def test_suspension_frozen_while_clock_stopped(self):
        s = ScoreboardState()
        s.add_suspension_home("7")
        s.running = True
        s.start_time = time.time() - 5
        s.update_time()
        s.stop_timer()

        # A minute of real time passes while the game clock is stopped
        # (ball out / time-out / half time) — served time must NOT advance.
        s.start_time = time.time() - 60
        s.update_time()
        self.assertEqual(s.home_suspensions[0].remaining, 115)
        self.assertEqual(s.elapsed_seconds, 5)

    def test_suspension_ticks_do_not_pass_period_cap(self):
        s = ScoreboardState()
        s.add_suspension_home("7")
        s.elapsed_seconds = 30 * 60 - 3  # period cap is 1800s
        s.running = True
        s.start_time = time.time() - 30

        # End-of-period emits "time_over" via the app module (pulls in
        # flask); stub it so this test needs no web deps.
        import types
        emitted = []
        stub = types.ModuleType("app")
        setattr(stub, "socketio", types.SimpleNamespace(emit=emitted.append))
        original, sys.modules["app"] = sys.modules.get("app"), stub
        try:
            s.update_time()
        finally:
            if original is None:
                del sys.modules["app"]
            else:
                sys.modules["app"] = original

        self.assertEqual(s.elapsed_seconds, 30 * 60)
        self.assertEqual(s.home_suspensions[0].remaining, 117)
        self.assertFalse(s.running)
        self.assertEqual(emitted, ["time_over"])

    def test_cleanup_drops_expired_suspensions(self):
        s = ScoreboardState()
        s.add_suspension_home("7")
        s.add_suspension_away("11")
        s.home_suspensions[0].remaining = 0
        s.cleanup_suspensions()
        self.assertEqual(s.home_suspensions, [])
        self.assertEqual(len(s.away_suspensions), 1)

    def test_legacy_wallclock_state_migrates_on_load(self):
        blob = json.dumps({
            "home_suspensions": [
                {"player": "9", "start_time": time.time() - 30, "duration": 120},
            ],
        })

        class FakeRedis:
            def get(self, key):
                return blob

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = original

        self.assertEqual(len(s.home_suspensions), 1)
        self.assertIn(s.home_suspensions[0].remaining, (89, 90, 91))


class ResetTest(unittest.TestCase):
    def test_reset_clears_shootout_and_visibility(self):
        s = ScoreboardState()
        s.start_shootout()
        s.add_shootout_attempt(True, True)
        s.add_shootout_attempt(False, False)
        s.hide_scorebug = True

        s.reset()

        self.assertFalse(s.shootout_active)
        self.assertEqual(s.home_shootout, [])
        self.assertEqual(s.away_shootout, [])
        self.assertFalse(s.hide_scorebug)

    def test_reset_still_clears_core_state(self):
        s = ScoreboardState()
        s.home_score = 21
        s.away_score = 20
        s.set_period_index(1)
        s.add_suspension_home("7")
        s.add_card_home("11", "yellow")

        s.reset()

        self.assertEqual(s.home_score, 0)
        self.assertEqual(s.away_score, 0)
        self.assertEqual(s.period_index, 0)
        self.assertEqual(s.elapsed_seconds, 0)
        self.assertFalse(s.running)
        self.assertEqual(s.home_suspensions, [])
        self.assertEqual(s.home_cards, [])


class ShootoutProtocolTest(unittest.TestCase):
    """Winner may only be forced after equal throw counts (IHF 2:2 Comment)."""

    def seq(self, s, home, away):
        for outcome in home:
            s.add_shootout_attempt(True, outcome)
        for outcome in away:
            s.add_shootout_attempt(False, outcome)

    def setUp(self):
        self.s = ScoreboardState()
        self.s.start_shootout()

    def test_no_winner_before_both_threw_five(self):
        # difference exists but away still has throws left in the first phase
        self.seq(self.s, [True, True, True, True, True],
                        [True, True, False, False])
        self.assertIsNone(self.s.suggested_shootout_winner())  # 5 vs 4
        self.s.add_shootout_attempt(False, False)
        self.assertEqual(self.s.suggested_shootout_winner(), "home")  # 5/5, 4–2

    def test_no_winner_on_early_equal_difference(self):
        self.seq(self.s, [True, True, True, True], [True, True, False, False])
        self.assertIsNone(self.s.suggested_shootout_winner())  # 3–2 at 4/4

    def test_tie_continues_then_decides_at_equal_count(self):
        self.seq(self.s, [True, True, True, False, False],
                        [True, True, True, False, False])
        self.assertIsNone(self.s.suggested_shootout_winner())  # 3–3 at 5/5
        self.s.add_shootout_attempt(True, True)   # 4–3, away still to throw
        self.assertIsNone(self.s.suggested_shootout_winner())
        self.s.add_shootout_attempt(False, False)  # 4–3 at 6/6
        self.assertEqual(self.s.suggested_shootout_winner(), "home")

    def test_confirm_requires_matching_suggestion_then_locks(self):
        self.seq(self.s, [True, True, True, True, True],
                        [True, True, False, False, False])
        self.s.confirm_shootout_winner("away")  # wrong: no-op
        self.assertIsNone(self.s.shootout_confirmed_winner)
        self.s.confirm_shootout_winner("home")
        self.assertEqual(self.s.shootout_confirmed_winner, "home")

        n_home = len(self.s.home_shootout)
        self.s.add_shootout_attempt(True, True)   # locked
        self.s.undo_shootout(True)                # locked
        self.assertEqual(len(self.s.home_shootout), n_home)

        self.s.unconfirm_shootout_winner()
        self.s.undo_shootout(True)                # unlocked
        self.assertEqual(len(self.s.home_shootout), n_home - 1)

    def test_next_team_alternates_by_starting_team(self):
        s = ScoreboardState()
        s.start_shootout(starting_team="away")
        self.assertEqual(s.next_shootout_team(), "away")
        s.add_shootout_attempt(False, True)
        self.assertEqual(s.next_shootout_team(), "home")
        s.add_shootout_attempt(True, True)
        self.assertEqual(s.next_shootout_team(), "away")

    def test_start_shootout_resets_previous_result(self):
        self.seq(self.s, [True] * 5, [False] * 5)
        self.s.confirm_shootout_winner("home")
        self.s.start_shootout("away")
        self.assertIsNone(self.s.shootout_confirmed_winner)
        self.assertEqual(self.s.home_shootout, [])
        self.assertEqual(self.s.shootout_starting_team, "away")

    def test_public_dict_exposes_protocol_fields(self):
        self.seq(self.s, [True] * 5, [False] * 5)
        d = self.s.to_public_dict()
        self.assertEqual(d["shootout_suggested_winner"], "home")
        self.assertIsNone(d["shootout_confirmed_winner"])
        self.assertEqual(d["shootout_next_team"], "home")  # 10 throws: first team again


class PunishmentProgressionTest(unittest.TestCase):
    """16:5/16:6d: the third suspension of a player is a disqualification."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_counts_accumulate_and_dq_on_third(self):
        self.s.add_suspension_home("7")
        self.s.add_suspension_home("#7")   # same player, normalized
        self.s.add_suspension_home("7")
        self.assertEqual(self.s.home_suspension_counts["7"], 3)
        self.assertEqual(self.s.home_disqualified, ["7"])
        self.assertNotIn("11", self.s.away_disqualified)

    def test_counts_survive_suspension_expiry(self):
        self.s.add_suspension_home("9")
        self.s.home_suspensions[0].remaining = 0
        self.s.cleanup_suspensions()
        self.assertEqual(self.s.home_suspensions, [])
        self.assertEqual(self.s.home_suspension_counts["9"], 1)  # kept!

    def test_undo_rolls_back_progression(self):
        for _ in range(3):
            self.s.add_suspension_home("7")
            self.s.delete_suspension_home(0)  # operator undoes each
        self.assertEqual(self.s.home_suspension_counts["7"], 0)
        self.assertEqual(self.s.home_disqualified, [])

    def test_two_players_third_suspension_each(self):
        for p in ("7", "11"):
            for _ in range(3):
                self.s.add_suspension_away(p)
        self.assertEqual(self.s.away_disqualified, ["7", "11"])
        self.assertEqual(self.s.away_suspension_counts, {"7": 3, "11": 3})

    def test_players_on_court_reflects_active_suspensions(self):
        d = self.s.to_public_dict()
        self.assertEqual(d["home_players_on_court"], 7)
        self.s.add_suspension_home("7")
        self.s.add_suspension_home("11")
        d = self.s.to_public_dict()
        self.assertEqual(d["home_players_on_court"], 5)
        self.assertEqual(d["away_players_on_court"], 7)

    def test_reset_clears_progression(self):
        for _ in range(3):
            self.s.add_suspension_home("7")
        self.s.reset()
        self.assertEqual(self.s.home_suspension_counts, {})
        self.assertEqual(self.s.home_disqualified, [])

    def test_legacy_load_gets_progression_defaults(self):
        blob = json.dumps({"home_suspensions": [
            {"player": "#4", "start_time": time.time(), "duration": 120},
        ]})

        class FakeRedis:
            def get(self, key):
                return blob

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = original
        self.assertEqual(s.home_suspensions[0].player, "4")
        self.assertEqual(s.home_suspension_counts, {})
        self.assertEqual(s.home_disqualified, [])


class ClockRulesTest(unittest.TestCase):
    """2:8 mandatory time-outs: whistle stop/resume, suspension announcement."""

    def test_whistle_stops_running_clock_and_resumes(self):
        s = ScoreboardState()
        s.start_timer()
        s.referee_whistle()
        self.assertFalse(s.running)
        s.referee_whistle()
        self.assertTrue(s.running)

    def test_suspension_announcement_stops_clock_by_default(self):
        s = ScoreboardState()
        s.start_timer()
        s.add_suspension_home("7")
        self.assertFalse(s.running)

    def test_auto_stop_can_be_disabled(self):
        s = ScoreboardState()
        s.auto_stop_on_suspension = False
        s.start_timer()
        s.add_suspension_away("11")
        self.assertTrue(s.running)

    def test_public_dict_exposes_clock_rule_fields(self):
        s = ScoreboardState()
        d = s.to_public_dict()
        self.assertTrue(d["auto_stop_on_suspension"])
        self.assertFalse(d["at_period_cap"])
        s.set_time("30:00")
        self.assertTrue(s.to_public_dict()["at_period_cap"])

    def test_legacy_blobs_default_auto_stop_on(self):
        class FakeRedis:
            def get(self, key):
                return json.dumps({"home_score": 3})

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = original
        self.assertTrue(s.auto_stop_on_suspension)


class MatchConfigurationTest(unittest.TestCase):
    """#10: halves length (2:1), overtime structure (2:2), end swaps (R10 Comm)."""

    def test_default_definitions_match_legacy_periods(self):
        defs = ScoreboardState().period_definitions()
        self.assertEqual([d[0] for d in defs], ["1st Half", "2nd Half", "60 Min"])
        self.assertEqual([d[1] for d in defs], [1800, 1800, 3600])
        self.assertEqual([d[2] for d in defs], [False, True, False])

    def test_youth_half_length_sets_caps(self):
        s = ScoreboardState()
        s.set_match_configuration(half_minutes=25)
        self.assertEqual([d[1] for d in s.period_definitions()][:2], [1500, 1500])
        # clock stops at the shortened cap
        s.elapsed_seconds = 1495
        s.running = True
        s.start_time = time.time() - 10
        import types as _types
        stub = _types.ModuleType("app")
        setattr(stub, "socketio", _types.SimpleNamespace(emit=lambda *_: None))
        original, sys.modules["app"] = sys.modules.get("app"), stub
        try:
            s.update_time()
        finally:
            if original is None:
                del sys.modules["app"]
            else:
                sys.modules["app"] = original
        self.assertEqual(s.elapsed_seconds, 25 * 60)
        self.assertFalse(s.running)

    def test_invalid_values_rejected(self):
        s = ScoreboardState()
        s.set_match_configuration(match_type="world-cup", half_minutes=17,
                                  overtime_enabled=None)
        self.assertEqual(s.match_type, "league")
        self.assertEqual(s.half_minutes, 30)

    def test_overtime_definitions_and_swap_flags(self):
        s = ScoreboardState()
        s.set_match_configuration(overtime_enabled=True)
        defs = s.period_definitions()
        self.assertEqual([d[0] for d in defs], [
            "1st Half", "2nd Half",
            "OT1 1st Half", "OT1 2nd Half",
            "OT2 1st Half", "OT2 2nd Half", "60 Min"])
        self.assertEqual([d[1] for d in defs], [1800, 1800, 300, 300, 300, 300, 3600])
        # swap only at half-time of regular time and of each OT period
        self.assertEqual([d[2] for d in defs],
                         [False, True, False, True, False, True, False])

    def test_next_period_swaps_only_where_required(self):
        s = ScoreboardState(home_team="A", away_team="B")
        s.set_match_configuration(overtime_enabled=True)
        s.next_period()                     # HT: swap
        self.assertEqual((s.home_team, s.away_team), ("B", "A"))
        s.next_period()                     # into OT1: coin toss, no swap
        self.assertEqual((s.home_team, s.away_team), ("B", "A"))
        s.next_period()                     # OT half-time: swap
        self.assertEqual((s.home_team, s.away_team), ("A", "B"))
        s.next_period()                     # into OT2: no swap
        self.assertEqual((s.home_team, s.away_team), ("A", "B"))

    def test_disabling_overtime_clamps_period_index(self):
        s = ScoreboardState()
        s.set_match_configuration(overtime_enabled=True)
        s.set_period_index(5)               # OT2 2nd Half
        s.set_match_configuration(overtime_enabled=False)
        s.set_period_index(s.period_index)  # what app.py does after config change
        self.assertEqual(s.period_index, 2)

    def test_config_survives_reset_and_loads_with_defaults(self):
        s = ScoreboardState()
        s.set_match_configuration(match_type="cup", half_minutes=20,
                                  overtime_enabled=True)
        s.reset()
        self.assertEqual((s.match_type, s.half_minutes, s.overtime_enabled),
                         ("cup", 20, True))
        d = s.to_public_dict()
        self.assertEqual(d["match_type"], "cup")
        self.assertEqual(len(d["period_names"]), 7)

        class FakeRedis:
            def get(self, key):
                return json.dumps({"home_score": 1})

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s2 = ScoreboardState.load()
        finally:
            state_mod.r = original
        self.assertEqual((s2.match_type, s2.half_minutes, s2.overtime_enabled),
                         ("league", 30, False))


class TechnicalTimeoutTest(unittest.TestCase):
    """#6: neutral interruption (2:8c) — clock stops, 1-minute countdown."""

    def test_technical_timeout_stops_clock_and_counts_down(self):
        s = ScoreboardState()
        s.start_timer()
        s.start_technical_timeout()
        self.assertFalse(s.running)
        d = s.to_public_dict()
        self.assertTrue(d["technical_timeout_active"])
        self.assertIn(d["technical_timeout_remaining"], (59, 60))

    def test_technical_timeout_expires(self):
        s = ScoreboardState()
        s.start_technical_timeout()
        s.technical_timeout_end = time.time() - 1
        s.update_timeouts()
        self.assertIsNone(s.technical_timeout_end)
        self.assertFalse(s.to_public_dict()["technical_timeout_active"])

    def test_reset_clears_technical_timeout(self):
        s = ScoreboardState()
        s.start_technical_timeout()
        s.reset()
        self.assertIsNone(s.technical_timeout_end)

    def test_team_timeouts_unaffected(self):
        s = ScoreboardState()
        s.start_timeout_home()
        s.start_technical_timeout()
        d = s.to_public_dict()
        self.assertTrue(d["home_timeout_active"])
        self.assertTrue(d["technical_timeout_active"])


class MatchLogTest(unittest.TestCase):
    """#5: chronological event log, persisted with state."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_events_are_logged_with_game_time(self):
        self.s.elapsed_seconds = 300
        self.s.log_event("goal", side="home")
        e = self.s.match_log[-1]
        self.assertEqual((e["type"], e["side"], e["clock"]), ("goal", "home", "05:00"))
        self.assertEqual(e["period"], "1st Half")

    def test_suspension_and_dq_logged(self):
        for _ in range(3):
            self.s.add_suspension_home("7")
        types = [(e["type"], e.get("player")) for e in self.s.match_log]
        self.assertEqual(types, [("suspension", "7")] * 3 + [("disqualification", "7")])

    def test_card_normalizes_color_and_logs(self):
        self.s.add_card_home("#3", color=None)
        e = self.s.match_log[-1]
        self.assertEqual((e["type"], e["detail"]), ("card", "yellow"))
        self.assertEqual(self.s.home_cards[0].color, "yellow")
        self.assertEqual(self.s.home_cards[0].player, "3")

    def test_period_changes_logged_only_on_change(self):
        self.s.next_period()
        types = [e["type"] for e in self.s.match_log]
        self.assertEqual(types, ["period", "break_start"])  # #7: + half-time break
        self.assertEqual(self.s.match_log[0]["detail"], "2nd Half")
        self.s.match_log.clear()
        self.s.set_period_index(self.s.period_index)  # no-op clamp
        self.assertEqual(self.s.match_log, [])
        self.s.set_period_index(0)
        self.assertEqual([e["type"] for e in self.s.match_log], ["period"])
        self.assertEqual(self.s.match_log[-1]["detail"], "1st Half")

    def test_shootout_and_technical_timeout_logged(self):
        self.s.add_shootout_attempt(True, False)
        self.s.start_technical_timeout()
        types = [(e["type"], e.get("side"), e.get("detail")) for e in self.s.match_log]
        self.assertEqual(types, [("7m", "home", "miss"), ("technical_timeout", None, None)])

    def test_delete_last(self):
        self.s.log_event("goal", side="home")
        self.s.log_event("goal", side="away")
        self.s.log_delete_last()
        self.assertEqual([e["side"] for e in self.s.match_log], ["home"])
        while self.s.match_log:
            self.s.log_delete_last()
        self.s.log_delete_last()  # empty is a no-op

    def test_reset_clears_log(self):
        self.s.log_event("goal", side="home")
        self.s.reset()
        self.assertEqual(self.s.match_log, [])

    def test_log_is_capped(self):
        for i in range(ScoreboardState.MAX_LOG_ENTRIES + 25):
            self.s.log_event("goal", side="home")
        self.assertEqual(len(self.s.match_log), ScoreboardState.MAX_LOG_ENTRIES)
        self.assertEqual(len(self.s.to_public_dict()["match_log"]),
                         ScoreboardState.MAX_LOG_ENTRIES)

    def test_legacy_blob_defaults_empty_log(self):
        blob = json.dumps({"home_score": 3, "away_score": 1})

        class FakeRedis:
            def get(self, key):
                return blob

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = original
        self.assertEqual(s.match_log, [])


class ScorerTest(unittest.TestCase):
    """#4: scorer number recorded per goal, brief overlay flash."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_goal_records_scorer_and_logs(self):
        self.s.goal("home", "#23")
        self.s.goal("home", "23")
        self.s.goal("home")
        self.assertEqual(self.s.home_score, 3)
        self.assertEqual(self.s.home_goal_scorers, ["23", "23", None])
        goals = [e for e in self.s.match_log if e["type"] == "goal"]
        self.assertEqual([e["player"] for e in goals], ["23", "23", None])

    def test_last_scorer_exposed(self):
        self.s.goal("away", "7")
        ls = self.s.to_public_dict()["last_scorer"]
        self.assertEqual((ls["side"], ls["player"]), ("away", "7"))

    def test_undo_goal_pops_scorer_and_clears_flash(self):
        self.s.goal("home", "9")
        self.s.undo_goal("home")
        self.assertEqual(self.s.home_score, 0)
        self.assertEqual(self.s.home_goal_scorers, [])
        self.assertIsNone(self.s.to_public_dict()["last_scorer"])

    def test_undo_other_side_keeps_flash(self):
        self.s.goal("home", "9")
        self.s.undo_goal("away")  # nothing to undo away
        self.assertIsNotNone(self.s.last_scorer)  # home flash untouched

    def test_reset_clears_scorers(self):
        self.s.goal("home", "1")
        self.s.reset()
        self.assertEqual(self.s.home_goal_scorers, [])
        self.assertIsNone(self.s.last_scorer)




class TimeoutQuotaTest(unittest.TestCase):
    """#1: 2:4 Comment — 3 TOs per match, max 2 per half, none in OT."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_timeouts_record_period_slot(self):
        self.s.start_timeout_home()                      # 1st Half
        self.s.next_period()                             # ends swap: the team
        self.s.start_timeout_away()                      # 2nd Half, same team
        self.s.start_timeout_away()                      # 2nd Half again
        self.assertEqual(self.s.away_timeouts_taken, ["half1", "half2", "half2"])
        q = self.s.to_public_dict()["away_timeouts"]
        self.assertEqual((q["total"], q["half1"], q["half2"]), (3, 1, 2))
        self.assertFalse(q["over_total"])
        self.assertFalse(q["over_half"])

    def test_over_quota_flags(self):
        # #81: over-quota is enforced now; flags stay for display only
        self.s.home_timeouts_taken = ["half1", "half1", "half2", "half2"]
        self.assertEqual(self.s.home_score, 0)
        self.assertTrue(self.s._timeout_quota(self.s.home_timeouts_taken)["over_total"])

    def test_two_in_first_half_flags_half_quota(self):
        self.s.away_timeouts_taken = ["half1", "half1"]
        self.assertFalse(self.s._timeout_quota(self.s.away_timeouts_taken)["over_half"])
        self.s.away_timeouts_taken.append("half1")
        self.assertTrue(self.s._timeout_quota(self.s.away_timeouts_taken)["over_half"])

    def test_ot_flag(self):
        self.s.set_match_configuration(overtime_enabled=True)
        for _ in range(4):
            self.s.next_period()  # 2nd Half -> OT1 1st Half (index 3 from 1st)
        self.s.start_timeout_home()
        q = self.s._timeout_quota(self.s.home_timeouts_taken)
        self.assertTrue(self.s._period_slot().startswith("ot"))
        self.assertTrue(q["ot_used"])

    def test_reset_clears_taken(self):
        self.s.start_timeout_home()
        self.s.reset()
        self.assertEqual(self.s.home_timeouts_taken, [])


class PassivePlayTest(unittest.TestCase):
    """#3: forewarning signal + 4-pass limit (7:4, Clarification 4)."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_arm_and_count(self):
        self.s.set_passive("home")
        self.assertEqual((self.s.passive_team, self.s.passive_passes), ("home", 4))
        for expected in (3, 2, 1, 0):
            self.s.passive_pass()
            self.assertEqual(self.s.passive_passes, expected)
        self.s.passive_pass()  # stays at 0
        self.assertEqual(self.s.passive_passes, 0)
        types = [e["type"] for e in self.s.match_log]
        self.assertEqual(types, ["passive_on", "passive_expired"])

    def test_expired_exposed(self):
        self.s.set_passive("away")
        for _ in range(4):
            self.s.passive_pass()
        d = self.s.to_public_dict()
        self.assertEqual((d["passive_team"], d["passive_expired"]), ("away", True))
        self.assertFalse(self.s.to_public_dict()["home_timeout_active"])

    def test_same_team_toggles_off(self):
        self.s.set_passive("home")
        self.s.set_passive("home")
        self.assertIsNone(self.s.passive_team)

    def test_other_team_reassigns(self):
        self.s.set_passive("home")
        self.s.set_passive("away")
        self.assertEqual(self.s.passive_team, "away")

    def test_pass_without_signal_noop(self):
        self.s.passive_pass()
        self.assertIsNone(self.s.passive_team)
        self.assertEqual(self.s.match_log, [])

    def test_cleared_by_goal_whistle_timeout_period(self):
        for action in (
            lambda: self.s.goal("away"),
            lambda: (self.s.start_timer(), self.s.referee_whistle()),
            lambda: self.s.start_technical_timeout(),
            lambda: self.s.next_period(),
        ):
            self.s.set_passive("home")
            action()
            self.assertIsNone(self.s.passive_team)

    def test_cleared_by_suspension(self):
        self.s.set_passive("home")
        self.s.add_suspension_away("5")
        self.assertIsNone(self.s.passive_team)

    def test_reset_clears(self):
        self.s.set_passive("home")
        self.s.reset()
        self.assertIsNone(self.s.passive_team)
        self.assertIsNone(self.s.passive_passes)


if __name__ == "__main__":
    unittest.main()


class BreakTimerTest(unittest.TestCase):
    """#7: 10-min half-time, 5 min before OT periods, 1 min OT halves."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_half_time_break_starts_on_next_period(self):
        self.s.next_period()  # 1st -> 2nd Half
        d = self.s.to_public_dict()
        self.assertTrue(d["break_active"])
        self.assertIn(d["break_remaining"], range(598, 601))

    def test_no_break_into_first_half(self):
        self.s.set_period_index(0)
        self.assertFalse(self.s.to_public_dict()["break_active"])

    def test_overtime_break_chain(self):
        s = ScoreboardState()
        s.set_match_configuration(overtime_enabled=True)
        breaks = [d[3] for d in s.period_definitions()]
        self.assertEqual(breaks, [0, 600, 300, 60, 300, 60, 0])

    def test_skip_break(self):
        self.s.next_period()
        self.s.skip_break()
        self.assertFalse(self.s.to_public_dict()["break_active"])

    def test_break_expires(self):
        self.s.next_period()
        self.s.break_end = time.time() - 1
        self.s.update_timeouts()
        self.assertIsNone(self.s.break_end)

    def test_reset_clears_break(self):
        self.s.next_period()
        self.s.reset()
        self.assertIsNone(self.s.break_end)

    def test_break_logged(self):
        self.s.next_period()
        types = [e["type"] for e in self.s.match_log]
        self.assertEqual(types, ["period", "break_start"])

    def test_legacy_blob_defaults_no_break(self):
        blob = json.dumps({"home_score": 2})

        class FakeRedis:
            def get(self, key):
                return blob

        original, state_mod.r = state_mod.r, FakeRedis()
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = original
        self.assertIsNone(s.break_end)
class ExportReportTest(unittest.TestCase):
    """#12: match report (JSON/CSV) built from state + scorer lists + log.

    app.py is imported under a private name with flask stubbed out, so
    only the pure report builders are exercised here."""

    @classmethod
    def setUpClass(cls):
        import importlib
        import types as _types
        saved = {}
        for name in ("flask", "flask_socketio"):
            saved[name] = sys.modules.get(name)
        flask_stub = _types.ModuleType("flask")

        class _App:
            def __init__(self, *a, **k): pass
            def route(self, *a, **k):
                return lambda fn: fn
            def run(self, *a, **k): pass
        flask_stub.Flask = _App
        flask_stub.render_template = lambda *a, **k: ""
        flask_stub.Response = lambda body, **k: body
        flask_stub.request = _types.SimpleNamespace(sid="test-sid")
        sys.modules["flask"] = flask_stub
        fso = _types.ModuleType("flask_socketio")
        fso.emit = lambda *a, **k: None
        fso.request = _types.SimpleNamespace(sid="test-sid")

        class _SO:
            def __init__(self, *a, **k): pass
            def on(self, *a, **k):
                return lambda fn: fn
            def start_background_task(self, *a, **k): pass
            def sleep(self, *a, **k): pass
        fso.SocketIO = _SO
        sys.modules["flask_socketio"] = fso
        try:
            cls.export = importlib.import_module("app")
        finally:
            del sys.modules["flask"], sys.modules["flask_socketio"]
            for name, orig in saved.items():
                if orig is not None:
                    sys.modules[name] = orig
            sys.modules.pop("app", None)

    def test_goals_per_player(self):
        g = self.export._goals_per_player(["7", "7", "11", None])
        self.assertEqual(g, {"7": 2, "": 1, "11": 1})

    def test_report_shape(self):
        s = ScoreboardState()
        s.home_team, s.away_team = "Eagles", "Ducks"
        s.goal("home", "7")
        s.goal("away", "3")
        s.add_suspension_home("9")
        r = self.export.build_report(s)
        self.assertEqual(r["final_score"], {"home": 1, "away": 1})
        self.assertEqual(r["goals_per_player"]["home"], {"7": 1})
        self.assertEqual([e["type"] for e in r["match_log"]],
                         ["goal", "goal", "suspension"])

    def test_csv_contains_header_and_timeline(self):
        s = ScoreboardState()
        s.home_team = "A Team"
        s.goal("home", "7")
        csv_text = self.export.report_csv(self.export.build_report(s))
        self.assertIn("A Team", csv_text)
        self.assertIn("Goals per player", csv_text)
        self.assertIn("Timeline", csv_text)
        self.assertIn("goal", csv_text)


class ShortNameTest(unittest.TestCase):
    """#34: display names never longer than 3 letters, optional."""

    def test_abbreviations(self):
        sn = ScoreboardState.short_name
        self.assertEqual(sn("Füchse Berlin"), "FÜC")
        self.assertEqual(sn("SG Flensburg"), "SG")
        self.assertEqual(sn("  eagles  "), "EAG")
        self.assertEqual(sn("A"), "A")

    def test_optional(self):
        sn = ScoreboardState.short_name
        self.assertEqual(sn(""), "")
        self.assertEqual(sn(None), "")
        self.assertEqual(sn("   "), "")

    def test_public_dict(self):
        s = ScoreboardState()
        s.home_team, s.away_team = "Füchse Berlin", ""
        d = s.to_public_dict()
        self.assertEqual(d["home_display_name"], "FÜC")
        self.assertEqual(d["away_display_name"], "")
        self.assertEqual(d["home_team"], "Füchse Berlin")  # control keeps full name



class ApplyUpdateTest(unittest.TestCase):
    """Handler payload validation: bad values are ignored, never crash
    the update and never abort the rest of the payload."""

    def _apply(self, data, s=None):
        s = s or ScoreboardState()
        apply_update(s, data)
        return s

    def test_garbage_score_ignored_rest_of_payload_applied(self):
        s = self._apply({"home_score": "abc", "away_score": 4})
        self.assertEqual(s.home_score, 0)
        self.assertEqual(s.away_score, 4)

    def test_scores_clamped(self):
        s = self._apply({"home_score": -5, "away_score": 10**9})
        self.assertEqual(s.home_score, 0)
        self.assertEqual(s.away_score, 999)

    def test_score_change_clamped(self):
        s = self._apply({"home_score_change": 10**9})
        self.assertEqual(s.home_score, 10)
        s = self._apply({"away_score": 20, "away_score_change": -50})
        self.assertEqual(s.away_score, 10)

    def test_colors_must_be_hex(self):
        s = self._apply({"home_color": "not-a-color", "away_color": "#00ff00"})
        self.assertEqual(s.home_color, ScoreboardState().home_color)
        self.assertEqual(s.away_color, "#00ff00")

    def test_text_fields_truncated(self):
        s = self._apply({"home_team": "x" * 500, "home_score_change": 1,
                         "home_scorer": "9" * 50})
        self.assertEqual(len(s.home_team), 60)
        self.assertEqual(s.home_goal_scorers, ["9" * 12])

    def test_set_time_clamped_to_period_cap(self):
        s = self._apply({"set_time": "99:99"})
        self.assertEqual(s.elapsed_seconds, 30 * 60)  # 1st Half cap

    def test_weird_types_never_raise(self):
        junk = {
            "home_score": None, "home_score_change": {}, "set_time": 5,
            "set_period_index": "x", "home_team": {"a": 1}, "home_color": 12345,
            "add_suspension_home": {"player": {"evil": 1}},
            "delete_card_home": "no", "match_config": "junk",
            "shootout_start": "x", "shootout_confirm": 5,
            "auto_stop_on_suspension": "yes", "hide_scorebug": 0,
        }
        s = self._apply(junk)  # must not raise
        self.assertIsInstance(s.home_team, str)

    def test_normal_flow_still_works(self):
        s = self._apply({"home_score_change": 2, "home_scorer": "7"})
        self.assertEqual(s.home_score, 2)
        self.assertEqual(s.home_goal_scorers, ["7", "7"])
        self.assertEqual([e["type"] for e in s.match_log], ["goal", "goal"])
        s = self._apply({"referee_whistle": True}, s)
        self.assertTrue(s.running)
        s = self._apply({"side_change": True}, s)
        self.assertEqual(s.away_score, 2)


class _FakePipe:
    """Minimal WATCH/MULTI semantics for testing mutate()."""

    def __init__(self, owner):
        self.owner = owner
        self.queue = []

    def watch(self, key):
        self.watched = key

    def get(self, key):
        return self.owner.store.get(key)

    def multi(self):
        self.in_multi = True

    def set(self, key, value):
        self.queue.append((key, value))

    def execute(self):
        if self.owner.fails_left > 0:
            self.owner.fails_left -= 1
            raise state_mod.redis.WatchError()
        for k, v in self.queue:
            self.owner.store[k] = v
        return [True] * len(self.queue)

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


class _FakeRedis:
    def __init__(self, fails_left=0):
        self.store = {}
        self.fails_left = fails_left

    def get(self, key):
        return self.store.get(key)

    def pipeline(self):
        return _FakePipe(self)


class MutateCASTest(unittest.TestCase):
    """mutate() must never lose a concurrent update (timer tick vs handler)."""

    def _mutate(self, fake, fn):
        old = state_mod.r
        state_mod.r = fake
        try:
            return state_mod.mutate(fn)
        finally:
            state_mod.r = old

    def test_clean_write(self):
        fake = _FakeRedis()
        s = self._mutate(fake, lambda st: setattr(st, "home_score", 5))
        self.assertEqual(s.home_score, 5)
        self.assertEqual(json.loads(fake.store[state_mod.REDIS_KEY])["home_score"], 5)

    def test_watch_error_retries_and_reapplies(self):
        fake = _FakeRedis(fails_left=1)
        calls = []

        def bump(st):
            calls.append(1)
            st.home_score += 1

        s = self._mutate(fake, bump)
        self.assertEqual(len(calls), 2)  # first attempt aborted, second committed
        self.assertEqual(s.home_score, 1)
        self.assertEqual(json.loads(fake.store[state_mod.REDIS_KEY])["home_score"], 1)

    def test_retries_are_bounded(self):
        fake = _FakeRedis(fails_left=99)
        with self.assertRaises(RuntimeError):
            self._mutate(fake, lambda st: None)

    def test_unknown_blob_keys_are_ignored(self):
        # A newer writer (or a corrupted/manual write) must not crash
        # every load: unknown fields are dropped, known ones kept.
        fake = _FakeRedis()
        fake.store[state_mod.REDIS_KEY] = json.dumps(
            {"home_score": 7, "poison": 1, "future_field": "x"})
        old = state_mod.r
        state_mod.r = fake
        try:
            s = ScoreboardState.load()
        finally:
            state_mod.r = old
        self.assertEqual(s.home_score, 7)



class LogVersionTest(unittest.TestCase):
    """#63: monotonic log change counter so broadcasts can omit the log."""

    def test_bumps_on_every_log_mutation(self):
        s = ScoreboardState()
        v0 = s.log_version
        s.log_event("goal", side="home")
        self.assertEqual(s.log_version, v0 + 1)
        s.log_delete_last()
        self.assertEqual(s.log_version, v0 + 2)
        s.log_delete_last()  # empty log: no bump, nothing changed
        self.assertEqual(s.log_version, v0 + 2)

    def test_reset_bumps_without_reusing_values(self):
        s = ScoreboardState()
        s.log_event("goal")
        v_before = s.log_version
        s.reset()
        s.log_event("goal")
        self.assertGreater(s.log_version, v_before)  # no version collision

    def test_exposed_and_legacy_default(self):
        s = ScoreboardState()
        self.assertEqual(s.to_public_dict()["log_version"], s.log_version)
        # old blob without the field loads with 0
        old = json.dumps({"home_score": 2, "match_log": []})
        s2 = ScoreboardState._from_raw(old)
        self.assertEqual(s2.log_version, 0)


class SideChangeDataSwapTest(unittest.TestCase):
    """side_change must move ALL per-team data with the teams."""

    def test_all_team_fields_follow_the_team(self):
        s = ScoreboardState(home_team="A", away_team="B")
        s.home_score, s.away_score = 3, 1
        s.home_color, s.away_color = "#111", "#222"
        s.add_suspension_home("7")
        s.add_card_home("9", "yellow")
        s.goal("home", "7")
        s.start_timeout_home()
        s.set_passive("home")
        s.start_shootout("home")

        s.side_change()

        self.assertEqual((s.home_team, s.away_team), ("B", "A"))
        self.assertEqual((s.home_score, s.away_score), (1, 4))  # goal() added one
        self.assertEqual((s.home_color, s.away_color), ("#222", "#111"))
        self.assertEqual(s.away_goal_scorers, ["7"])   # goals follow team A
        self.assertEqual(s.home_goal_scorers, [])
        self.assertEqual(len(s.away_suspensions), 1)
        self.assertEqual(s.away_suspension_counts.get("7"), 1)
        self.assertIsNone(s.home_suspension_counts.get("7"))
        self.assertEqual(len(s.away_cards), 1)
        self.assertEqual(s.away_timeouts_taken, ["half1"])
        self.assertIsNotNone(s.away_timeout_end)
        self.assertIsNone(s.home_timeout_end)
        self.assertEqual(s.passive_team, "away")       # signal follows team A
        self.assertEqual(s.shootout_starting_team, "away")

    def test_halftime_auto_swap_keeps_scorers_with_teams(self):
        # The real-world path: 2nd Half entry auto-swaps ends.
        s = ScoreboardState()
        s.goal("away", "9")            # team B scores in half 1
        s.next_period()                # -> 2nd Half, auto side_change
        self.assertEqual(s.period_name, "2nd Half")
        s.goal("home", "12")           # team B (now home slot) scores again
        self.assertEqual(s.home_goal_scorers, ["9", "12"])
        self.assertEqual(s.away_goal_scorers, [])

    def test_suspension_progression_follows_team_across_sides(self):
        # 16:5: three suspensions of the SAME PLAYER must accumulate even
        # across the halftime side change.
        s = ScoreboardState()
        s.add_suspension_home("7")
        s.side_change()                # team moves to the away slot
        s.add_suspension_away("7")
        self.assertEqual(s.away_suspension_counts["7"], 2)
        self.assertIsNone(s.home_suspension_counts.get("7"))
        s.side_change()                # and back again
        s.add_suspension_home("7")
        self.assertEqual(s.home_suspension_counts["7"], 3)
        self.assertIn("7", s.home_disqualified)


    def test_double_side_change_is_identity(self):
        from dataclasses import asdict
        s = ScoreboardState()
        s.goal("home", "7")
        s.add_card_away("11", "red")
        s.set_passive("away")
        before = asdict(s)
        s.side_change()
        s.side_change()
        self.assertEqual(asdict(s), before)

class ClockDriftTest(unittest.TestCase):
    """The broadcast clock must not lose time to timer-loop overhead."""

    def test_subsecond_remainder_carries_to_next_tick(self):
        s = ScoreboardState(running=True)
        t0 = time.time()
        s.start_time = t0 - 1.02
        s.update_time()
        self.assertEqual(s.elapsed_seconds, 1)
        # start_time must move by exactly one second, keeping the 0.02 s
        # remainder — NOT snap to now (which discarded it every tick).
        self.assertAlmostEqual(s.start_time, t0 - 0.02, delta=0.05)

    def test_catchup_after_thread_stall(self):
        s = ScoreboardState(running=True)
        s.start_time = time.time() - 5.7
        s.update_time()
        self.assertEqual(s.elapsed_seconds, 5)
        self.assertLess(s.start_time, time.time() - 0.5)  # ~0.7 s kept

    def test_no_drift_with_slow_ticks(self):
        # 600 ticks that each took 1.03 s of real time (30 ms loop
        # overhead). Old code lost ~18 s here; correct code keeps the
        # remainder and reaches the full 618 s.
        s = ScoreboardState(running=True)
        s.start_time = time.time()
        for _ in range(600):
            s.start_time -= 1.03  # emulate real time passing since last tick
            s.update_time()
        self.assertGreaterEqual(s.elapsed_seconds, 617)
