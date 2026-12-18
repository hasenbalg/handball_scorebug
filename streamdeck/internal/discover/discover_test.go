package discover

import "testing"

func TestParseAnnouncement(t *testing.T) {
	if p, ok := ParseAnnouncement([]byte(`{"magic": "handball-scorebug", "port": 80}`)); !ok || p != 80 {
		t.Fatalf("valid announcement rejected: %v %v", p, ok)
	}
	for _, bad := range []string{
		`{"magic": "other", "port": 80}`,
		`{"magic": "handball-scorebug", "port": 0}`,
		`{"magic": "handball-scorebug", "port": 70000}`,
		`{"magic": "handball-scorebug"}`,
		`not json`, ``} {
		if _, ok := ParseAnnouncement([]byte(bad)); ok {
			t.Errorf("should reject: %q", bad)
		}
	}
}

func TestServerURL(t *testing.T) {
	if got := (Server{Host: "10.0.0.5", Port: 80}).URL(); got != "http://10.0.0.5:80" {
		t.Errorf("URL = %s", got)
	}
}

func TestFindNoServer(t *testing.T) {
	// With no server on the network Find must simply return empty
	// after the timeout, never hang or panic.
	servers := Find(1 * 1000 * 1000 * 1000) // 1ms
	if len(servers) != 0 {
		t.Logf("saw %d servers (a real scorebug may be running)", len(servers))
	}
}
