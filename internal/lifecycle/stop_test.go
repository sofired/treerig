package lifecycle

import (
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/logger"
)

func TestStop(t *testing.T) {
	t.Run("stops listening and ends its goroutine once a command finished uninterrupted", func(t *testing.T) {
		before := runtime.NumGoroutine()
		fake := newFakeOS()
		life := NewLifecycle(fake, logger.Silent{})
		life.Start()
		life.Stop()
		life.Stop() // twice is harmless
		life.Close()
		life.Close()

		fake.mu.Lock()
		stopped := fake.stopped
		fake.mu.Unlock()
		if !stopped {
			t.Fatal("the signal registration was not stopped")
		}
		deadline := time.Now().Add(2 * time.Second)
		for runtime.NumGoroutine() > before {
			if time.Now().After(deadline) {
				t.Fatalf("goroutines: %d before, %d after", before, runtime.NumGoroutine())
			}
			time.Sleep(5 * time.Millisecond)
		}
		if life.Pending() != 0 {
			t.Fatal("stopping recorded a signal")
		}
	})
}

func TestSIGPIPE(t *testing.T) {
	t.Run("is notified, and kept by Stop until Close", func(t *testing.T) {
		fake := newFakeOS()
		life := NewLifecycle(fake, logger.Silent{})
		life.Start()
		fake.mu.Lock()
		got := fake.pipeCh
		fake.mu.Unlock()
		if got == nil {
			t.Fatal("SIGPIPE was not notified")
		}
		life.Stop()
		if life.pipeCh == nil {
			t.Fatal("Stop ended the SIGPIPE handling the final report still needs")
		}
		life.Close()
		if life.pipeCh != nil {
			t.Fatal("Close left the SIGPIPE handling in place")
		}
	})

	t.Run("is left alone when it was already ignored", func(t *testing.T) {
		fake := newFakeOS()
		fake.ignored[syscall.SIGPIPE] = true
		life := NewLifecycle(fake, logger.Silent{})
		life.Start()
		fake.mu.Lock()
		got := fake.pipeCh
		fake.mu.Unlock()
		if got != nil {
			t.Fatal("an ignored SIGPIPE was notified, which would un-ignore it")
		}
		life.Close()
	})
}
