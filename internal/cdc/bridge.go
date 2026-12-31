package cdc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// errPosition stops the bridge from starting at a position nobody checked.
var errPosition = errors.New("unusable bridge position")

var releaseText = regexp.MustCompile(`^([0-9]{1,5})\.([0-9]{1,3})\.([0-9]{1,3})$`)
var versionText = regexp.MustCompile(`^TigerBeetle version ([0-9.]+)(\+|\s|$)`)

func parseRelease(text string) (v [3]int, ok bool) {
	m := releaseText.FindStringSubmatch(text)
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

// checkPosition returns the timestamp the bridge stored, exactly. Passing it
// as an option skips TigerBeetle's own checks, so all of them are made here.
func checkPosition(d amqp.Delivery, installed string) (string, error) {
	if d.MessageCount != 0 || len(d.Body) != 0 {
		return "", fmt.Errorf("%w: unexpected message", errPosition)
	}
	timestamp, ok := d.Headers["timestamp"].(int64)
	if !ok || timestamp <= 0 {
		return "", fmt.Errorf("%w: timestamp", errPosition)
	}
	text, _ := d.Headers["release"].(string)
	stored, ok := parseRelease(text)
	current, known := parseRelease(installed)
	if !ok || !known {
		return "", fmt.Errorf("%w: release", errPosition)
	}
	for i := range stored {
		if stored[i] > current[i] {
			return "", fmt.Errorf("%w: stored by release %s, installed %s", errPosition, text, installed)
		}
		if stored[i] < current[i] {
			break
		}
	}
	return strconv.FormatInt(timestamp, 10), nil
}

// Position reads the bridge's stored position and leaves it in the queue. It
// returns the option to start the bridge with, or none when nothing is stored.
// See specs/bridge.
func Position(ctx context.Context, conn *amqp.Connection, bin string, cluster uint64) ([]string, error) {
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err != nil {
		return nil, fmt.Errorf("%w: installed release: %v", errPosition, err)
	}
	version := versionText.FindSubmatch(out)
	if version == nil {
		return nil, fmt.Errorf("%w: installed release", errPosition)
	}
	// A missing queue closes the channel, so this read has its own.
	ch, err := conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errPosition, err)
	}
	d, found, err := ch.Get(fmt.Sprintf("tigerbeetle.internal.progress.%d", cluster), false)
	var missing *amqp.Error
	if errors.As(err, &missing) && missing.Code == amqp.NotFound {
		return nil, nil
	}
	if err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("%w: %v", errPosition, err)
	}
	if !found {
		return nil, ch.Close()
	}
	timestamp, invalid := checkPosition(d, string(version[1]))
	if err = errors.Join(d.Nack(false, true), ch.Close()); err != nil {
		return nil, fmt.Errorf("%w: not returned to the queue: %v", errPosition, err)
	}
	if invalid != nil {
		return nil, invalid
	}
	return []string{"--timestamp-last=" + timestamp}, nil
}

// bridge starts TigerBeetle's event bridge and starts it again when it dies.
type bridge struct {
	conn           *amqp.Connection
	bin, addr      string
	cluster        uint64
	exchange       string
	stderr         io.Writer
	restarts       int
	delay, healthy time.Duration
}

func newBridge(conn *amqp.Connection, bin, addr string, stderr io.Writer) *bridge {
	return &bridge{conn: conn, bin: bin, addr: addr, cluster: 7001, exchange: exchange, stderr: stderr, restarts: 5, delay: time.Second, healthy: time.Minute}
}

func (b *bridge) start(ctx context.Context) (*exec.Cmd, error) {
	position, err := Position(ctx, b.conn, b.bin, b.cluster)
	if err != nil {
		return nil, err
	}
	args := append([]string{"amqp", "--addresses=" + b.addr, fmt.Sprintf("--cluster=%d", b.cluster), "--host=127.0.0.1", "--vhost=/", "--user=fixture", "--password=fixture", "--publish-exchange=" + b.exchange, "--idle-interval-ms=100"}, position...)
	cmd := exec.CommandContext(ctx, b.bin, args...)
	cmd.Stderr = b.stderr
	return cmd, cmd.Start()
}

// supervise returns when ctx ends, when a start fails, or when the bridge has
// died once more than it may be restarted. A healthy run resets the count.
func (b *bridge) supervise(ctx context.Context, wait func() error, start func(context.Context) (func() error, error)) error {
	for deaths := 1; ; deaths++ {
		began := time.Now()
		err := wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(began) >= b.healthy {
			deaths = 1
		}
		if deaths > b.restarts {
			return fmt.Errorf("CDC bridge exited %d times in a row: %v", deaths, err)
		}
		delay := b.delay << (deaths - 1)
		log.Printf("CDC bridge exited: %v; restart %d of %d in %s", err, deaths, b.restarts, delay)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		if wait, err = start(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("CDC bridge not restarted: %w", err)
		}
	}
}

// run starts the bridge before it returns and reports its final failure once.
func (b *bridge) run(ctx context.Context, failure chan<- error) error {
	start := func(ctx context.Context) (func() error, error) {
		cmd, err := b.start(ctx)
		if err != nil {
			return nil, err
		}
		return cmd.Wait, nil
	}
	wait, err := start(ctx)
	if err != nil {
		return err
	}
	go func() { failure <- b.supervise(ctx, wait, start) }()
	return nil
}
