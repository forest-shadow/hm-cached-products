package redis

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestClientOperationsHaveBoundedDeadlines(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	defer close(done)
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				<-done // Deliberately never answer Redis commands.
			}()
		}
	}()

	observed := map[string]int{}
	client, err := NewClient(listener.Addr().String(), 25*time.Millisecond, func(operation, result string, duration time.Duration) {
		if result != "error" || duration <= 0 {
			t.Errorf("Redis observation %s: result=%s duration=%s, want error and positive duration", operation, result, duration)
		}
		observed[operation]++
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, operation := range []struct {
		name          string
		wantOperation string
		run           func() error
	}{
		{
			name:          "get",
			wantOperation: "redis.Client.Get",
			run: func() error {
				_, err := client.Get(context.Background(), "key")
				return err
			},
		},
		{
			name:          "set",
			wantOperation: "redis.Client.Set",
			run: func() error {
				return client.Set(context.Background(), "key", []byte("value"), time.Second)
			},
		},
		{
			name:          "delete",
			wantOperation: "redis.Client.Delete",
			run: func() error {
				return client.Delete(context.Background(), "key")
			},
		},
		{name: "acquire", wantOperation: "redis.Client.TryAcquire", run: func() error {
			_, err := client.TryAcquire(context.Background(), "key:lock", "token", time.Second)
			return err
		}},
		{name: "release", wantOperation: "redis.Client.Release", run: func() error {
			_, err := client.Release(context.Background(), "key:lock", "token")
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			start := time.Now()
			err := operation.run()
			if err == nil {
				t.Fatal("operation error = nil, want timeout")
			}
			if !strings.HasPrefix(err.Error(), operation.wantOperation+":") {
				t.Fatalf("operation error = %q, want prefix %q", err, operation.wantOperation)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("Redis operation was not bounded: %v", elapsed)
			}
		})
	}
	for _, operation := range []string{"get", "set", "delete", "acquire", "release"} {
		if observed[operation] != 1 {
			t.Errorf("Redis %s observations = %d, want 1", operation, observed[operation])
		}
	}
}
