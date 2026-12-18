package sio

import (
	"os"
	"time"
)

func liveURL() string { return os.Getenv("SCOREBUG_URL") }

func timeout() <-chan time.Time { return time.After(5 * time.Second) }
