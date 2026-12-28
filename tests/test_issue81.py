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
    """#81: in-game 7m goal/miss actions."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_seven_m_goal_scores_and_tags_log(self):
        apply_update(self.s, {"home_7m": 9})
        self.assertEqual(self.s.home_score, 1)
        entry = self.s.match_log[-1]
        self.assertEqual(entry["type"], "goal")
        self.assertEqual(entry["detail"], "7m")
        self.assertEqual(entry["player"], "9")
        self.assertEqual(self.s.home_goal_scorers[-1], "9")

    def test_seven_m_miss_no_score_but_logged(self):
        apply_update(self.s, {"away_7m_miss": "7"})
        self.assertEqual(self.s.away_score, 0)
        entry = self.s.match_log[-1]
        self.assertEqual(entry["type"], "7m")
        self.assertEqual(entry["detail"], "miss")
        self.assertEqual(entry["side"], "away")
        self.assertEqual(entry["player"], "7")


class AnnotateLastTest(unittest.TestCase):
    """#81: the deck's number pad attaches the jersey number after the
    event was already applied."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_annotates_last_goal(self):
        apply_update(self.s, {"home_score_change": 1})
        self.assertIsNone(self.s.match_log[-1]["player"])
        self.assertTrue(self.s.annotate_last("home", 11))
        self.assertEqual(self.s.match_log[-1]["player"], "11")
        self.assertEqual(self.s.home_goal_scorers[-1], "11")
        self.assertEqual(self.s.last_scorer["player"], "11")

    def test_only_unannotated_events_of_that_side(self):
        apply_update(self.s, {"home_score_change": 1})
        apply_update(self.s, {"away_score_change": 1})
        self.assertFalse(self.s.annotate_last("away", 5) is False)
        self.assertEqual(self.s.match_log[-1]["player"], "5")
        self.assertEqual(self.s.match_log[0]["player"], None)

    def test_annotate_via_apply_update(self):
        apply_update(self.s, {"away_7m_miss": True})
        apply_update(self.s, {"annotate_last": {"side": "away", "player": 3}})
        self.assertEqual(self.s.match_log[-1]["player"], "3")

    def test_no_target_returns_false(self):
        self.assertFalse(self.s.annotate_last("home", 7))


if __name__ == "__main__":
    unittest.main()
