import os
import sys
import time
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "app"))

from state import ScoreboardState  # noqa: E402


class TimeoutQuotaTest(unittest.TestCase):
    """#48: visual indicators for taken team time-outs, quota per 2:4
    Comment — 3 TOs per match, max 2 per half, none in overtime."""

    def setUp(self):
        self.s = ScoreboardState()

    def test_timeouts_record_period_slot(self):
        self.s.start_timeout_home()                      # 1st Half
        self.s.next_period()                             # ends swap: same team
        self.s.start_timeout_away()                      # 2nd Half, away slot
        self.s.start_timeout_away()                      # 2nd Half again
        self.assertEqual(self.s.away_timeouts_taken, ["half1", "half2", "half2"])
        q = self.s.to_public_dict()["away_timeouts"]
        self.assertEqual((q["total"], q["half1"], q["half2"]), (3, 1, 2))
        self.assertFalse(q["over_total"])
        self.assertFalse(q["over_half"])

    def test_over_quota_flags(self):
        # #81: over-quota states are now ENFORCED (start_timeout no-ops);
        # the flags remain for display, so build the over-quota list
        # directly.
        self.s.home_timeouts_taken = ["half1", "half1", "half2", "half2"]
        self.assertTrue(self.s._timeout_quota(self.s.home_timeouts_taken)["over_total"])
        self.s.start_timeout_home()  # enforced: must be a no-op
        self.assertEqual(len(self.s.home_timeouts_taken), 4)

    def test_third_timeout_in_one_half_flags_half_quota(self):
        self.s.away_timeouts_taken = ["half1", "half1"]
        self.assertFalse(self.s._timeout_quota(self.s.away_timeouts_taken)["over_half"])
        self.s.away_timeouts_taken.append("half1")
        self.assertTrue(self.s._timeout_quota(self.s.away_timeouts_taken)["over_half"])

    def test_ot_slot_and_flag(self):
        self.s.next_period()
        self.s.next_period()  # -> "60 Min" counts as overtime slot
        self.assertTrue(self.s._period_slot().startswith("ot"))
        self.s.start_timeout_home()
        self.assertTrue(self.s._timeout_quota(self.s.home_timeouts_taken)["ot_used"])

    def test_public_dict_exposes_quota_view(self):
        self.s.start_timeout_away()
        q = self.s.to_public_dict()["away_timeouts"]
        self.assertEqual(
            q,
            {"total": 1, "max": 3, "half1": 1, "half2": 0, "ot": 0,
             "over_total": False, "over_half": False, "ot_used": False,
             "available": True, "reason": ""},
        )

    def test_reset_clears_taken(self):
        self.s.start_timeout_home()
        self.s.reset()
        self.assertEqual(self.s.home_timeouts_taken, [])

    def test_undo_pops_last_slot_and_cancels_timer(self):
        self.s.start_timeout_home()          # half1
        self.s.next_period()                 # ends swap: team now away
        self.s.start_timeout_away()          # half2
        self.s.undo_timeout_away()
        self.assertEqual(self.s.away_timeouts_taken, ["half1"])
        self.assertIsNone(self.s.away_timeout_end)
        q = self.s.to_public_dict()["away_timeouts"]
        self.assertEqual((q["total"], q["half1"], q["half2"]), (1, 1, 0))

    def test_undo_without_timeouts_is_noop(self):
        self.s.undo_timeout_home()
        self.s.undo_timeout_away()
        self.assertEqual(self.s.home_timeouts_taken, [])
        self.assertEqual(self.s.away_timeouts_taken, [])
        self.assertIsNone(self.s.home_timeout_end)
        self.assertIsNone(self.s.away_timeout_end)

    def test_undo_after_expiry_only_removes_dot(self):
        self.s.start_timeout_away()
        self.s.away_timeout_end = time.time() - 1  # simulate expired timer
        self.s.update_timeouts()
        self.s.undo_timeout_away()
        self.assertEqual(self.s.away_timeouts_taken, [])


if __name__ == "__main__":
    unittest.main()
