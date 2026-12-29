import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "app"))

from state import ScoreboardState, apply_update  # noqa: E402


class TimeoutPolicyTest(unittest.TestCase):
    """#81: max 3 per match, max 2 per half, max 1 from minute 55,
    enforced server-side with an 'available' flag for clients."""

    def setUp(self):
        self.s = ScoreboardState()

    def _home_q(self):
        return self.s.to_public_dict()["home_timeouts"]

    def test_fresh_state_available(self):
        q = self._home_q()
        self.assertTrue(q["available"])
        self.assertEqual(q["reason"], "")

    def test_third_timeout_is_last(self):
        self.s.start_timeout_home()
        self.s.start_timeout_home()  # 2 in 1st half = half quota spent
        self.s.period_index = 1      # 2nd half: one more is allowed
        self.s.start_timeout_home()
        q = self._home_q()
        self.assertEqual(q["total"], 3)
        self.assertFalse(q["available"])
        self.assertEqual(q["reason"], "total")
        self.s.start_timeout_home()  # must be a no-op
        self.assertEqual(len(self.s.home_timeouts_taken), 3)

    def test_two_per_half_max(self):
        self.s.start_timeout_home()
        self.s.start_timeout_home()
        q = self._home_q()
        self.assertFalse(q["available"])
        self.assertEqual(q["reason"], "half")
        self.s.start_timeout_home()
        self.assertEqual(len(self.s.home_timeouts_taken), 2)

    def test_second_half_quota_resets(self):
        self.s.start_timeout_home()
        self.s.start_timeout_home()
        self.s.period_index = 1  # 2nd Half
        self.assertTrue(self._home_q()["available"])

    def test_late_window_allows_only_one(self):
        # 2nd half, 25:00 played of a 2x30 match => match minute 55
        self.s.period_index = 1
        self.s.elapsed_seconds = 25 * 60
        self.assertTrue(self._home_q()["available"])
        self.s.start_timeout_home()
        q = self._home_q()
        self.assertFalse(q["available"])
        self.assertEqual(q["reason"], "late")
        self.s.start_timeout_home()
        self.assertEqual(len(self.s.home_timeouts_taken), 1)

    def test_undo_restores_availability(self):
        for _ in range(3):
            self.s.start_timeout_home()
        self.s.undo_timeout_home()
        self.assertTrue(self._home_q()["available"])

    def test_overtime_blocks_after_one(self):
        self.s.home_timeouts_taken.append("ot")
        q = self._home_q()
        self.assertFalse(q["available"])
        self.assertEqual(q["reason"], "overtime")


class SevenMetreTest(unittest.TestCase):
    """#81/#88: in-game 7m goal/miss actions (team-level, no numbers)."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_seven_m_goal_scores_and_tags_log(self):
        apply_update(self.s, {"home_7m": True})
        self.assertEqual(self.s.home_score, 1)
        entry = self.s.match_log[-1]
        self.assertEqual(entry["type"], "goal")
        self.assertEqual(entry["detail"], "7m")
        self.assertNotIn("player", entry)

    def test_seven_m_miss_no_score_but_logged(self):
        apply_update(self.s, {"away_7m_miss": True})
        self.assertEqual(self.s.away_score, 0)
        entry = self.s.match_log[-1]
        self.assertEqual(entry["type"], "7m")
        self.assertEqual(entry["detail"], "miss")
        self.assertEqual(entry["side"], "away")

    def test_legacy_number_payload_still_tolerated(self):
        # old deck builds may send a number as the value — ignored
        apply_update(self.s, {"home_7m": 9})
        self.assertEqual(self.s.home_score, 1)


class NoPlayerNumbersTest(unittest.TestCase):
    """#88: the whole player-number surface is gone from the state."""

    def test_apply_update_has_no_scorer_or_annotate_keys(self):
        s = ScoreboardState()
        apply_update(s, {"home_score_change": 1, "home_scorer": "7",
                         "annotate_last": {"side": "home", "player": 7}})
        self.assertEqual(s.home_score, 1)
        self.assertFalse(hasattr(s, "annotate_last"))
        self.assertFalse(hasattr(s, "home_goal_scorers"))

    def test_card_and_suspension_apply_without_player(self):
        s = ScoreboardState()
        apply_update(s, {"add_card_home": True,
                         "add_card_away": {"card": "red"},
                         "add_suspension_home": True})
        self.assertEqual(s.home_cards[0].color, "yellow")
        self.assertEqual(s.away_cards[0].color, "red")
        self.assertEqual(len(s.home_suspensions), 1)


if __name__ == "__main__":
    unittest.main()
