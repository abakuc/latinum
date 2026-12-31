package cdc

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestPositionIsExactOrRefused(t *testing.T) {
	at := func(timestamp, release any) amqp.Delivery {
		return amqp.Delivery{Headers: amqp.Table{"timestamp": timestamp, "release": release}}
	}
	for low := range int64(256) {
		if got, err := checkPosition(at(int64(0x18f66bfc6633c300)+low, "0.18.2"), "0.18.2"); err != nil || got != strconv.FormatInt(0x18f66bfc6633c300+low, 10) {
			t.Fatal(low, got, err)
		}
	}
	for _, ok := range []struct {
		timestamp int64
		release   string
	}{{1, "0.18.2"}, {math.MaxInt64, "0.18.1"}, {5, "0.9.255"}} {
		if _, err := checkPosition(at(ok.timestamp, ok.release), "0.18.2"); err != nil {
			t.Fatal(ok, err)
		}
	}
	extra := at(int64(5), "0.18.2")
	extra.Headers["plugin"] = "ignored"
	if got, err := checkPosition(extra, "0.18.2"); err != nil || got != "5" {
		t.Fatal(got, err)
	}
	second, body := at(int64(5), "0.18.2"), at(int64(5), "0.18.2")
	second.MessageCount, body.Body = 1, []byte("x")
	for name, d := range map[string]amqp.Delivery{
		"no headers": {}, "zero": at(int64(0), "0.18.2"), "negative": at(int64(-1), "0.18.2"),
		"text timestamp": at("5", "0.18.2"), "narrow timestamp": at(int32(5), "0.18.2"),
		"no release": at(int64(5), nil), "bad release": at(int64(5), "0.18"),
		"newer patch": at(int64(5), "0.18.3"), "newer minor": at(int64(5), "0.19.0"), "newer major": at(int64(5), "1.0.0"),
		"second message": second, "body": body,
	} {
		if got, err := checkPosition(d, "0.18.2"); !errors.Is(err, errPosition) || got != "" {
			t.Error(name, got, err)
		}
	}
	if _, err := checkPosition(at(int64(5), "0.18.2"), "unknown"); !errors.Is(err, errPosition) {
		t.Error("unknown installed release accepted")
	}
}

func TestBridgeRestartsAreLimited(t *testing.T) {
	died := errors.New("died")
	b := &bridge{restarts: 5, delay: time.Millisecond, healthy: time.Hour}
	starts := 0
	wait := func() error { return died }
	start := func(context.Context) (func() error, error) {
		if starts++; starts > 9 {
			return nil, errors.New("no limit")
		}
		return wait, nil
	}
	if err := b.supervise(t.Context(), wait, start); err == nil || !strings.Contains(err.Error(), "6 times") || starts != 5 {
		t.Fatal(starts, err)
	}

	// A healthy run starts the count again, so one death a day never adds up.
	b.healthy, starts = 0, 0
	b.delay = time.Microsecond
	stop := errors.New("stop")
	start = func(context.Context) (func() error, error) {
		if starts++; starts == 20 {
			return nil, stop
		}
		return wait, nil
	}
	if err := b.supervise(t.Context(), wait, start); !errors.Is(err, stop) || starts != 20 {
		t.Fatal(starts, err)
	}

	// An unusable position is final, not another attempt.
	b.healthy, starts = time.Hour, 0
	start = func(context.Context) (func() error, error) { starts++; return nil, errPosition }
	if err := b.supervise(t.Context(), wait, start); !errors.Is(err, errPosition) || starts != 1 {
		t.Fatal(starts, err)
	}
}

func TestShutdownNeverRestartsTheBridge(t *testing.T) {
	b := &bridge{restarts: 5, delay: time.Hour, healthy: time.Hour}
	start := func(context.Context) (func() error, error) {
		t.Error("restarted")
		return nil, errors.New("restarted")
	}
	// While it runs, and while waiting to restart.
	for _, during := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		wait := func() error {
			if during {
				cancel()
			} else {
				time.AfterFunc(10*time.Millisecond, cancel)
			}
			return errors.New("killed")
		}
		if err := b.supervise(ctx, wait, start); !errors.Is(err, context.Canceled) {
			t.Fatal(during, err)
		}
		cancel()
	}
}
