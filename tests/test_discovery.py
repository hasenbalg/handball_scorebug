"""Discovery protocol tests (no sockets needed)."""
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "app"))

import discovery  # noqa: E402


class DiscoveryTest(unittest.TestCase):
    def test_announcement_roundtrip(self):
        self.assertEqual(discovery.parse_announcement(discovery.announcement()),
                         discovery.ADVERTISE_PORT)

    def test_advertise_port_override(self):
        data = discovery.announcement(8080)
        self.assertEqual(discovery.parse_announcement(data), 8080)

    def test_rejects_foreign_and_garbage(self):
        for bad in (b'{"magic": "other", "port": 80}',
                    b'{"magic": "handball-scorebug", "port": 0}',
                    b'{"magic": "handball-scorebug", "port": 99999}',
                    b'not json', b'', b'\xff\xfe'):
            self.assertIsNone(discovery.parse_announcement(bad), bad)


if __name__ == "__main__":
    unittest.main()
