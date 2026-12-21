package migration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// SourceID identifies one frozen export within the authenticated tenant.
// The caller supplies the tenant and trusted pins separately from the file.
type Input struct {
	SourceID  string
	Snapshot  Snapshot
	Financial Financial
	Business  *Business
}
type Result struct {
	Pins      Pins
	Financial Projection
	Business  *Business
	Unmapped  []string
}

const maxBytes = 4 << 20

// Decode accepts the exact encoding produced by json.Marshal, with optional
// surrounding whitespace. A duplicate key, alias, unknown field or discarded
// field would change the re-encoded bytes and is rejected.
func Decode(src io.Reader) (Input, error) {
	raw, err := io.ReadAll(io.LimitReader(src, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return Input{}, blocked
	}
	var in Input
	if json.Unmarshal(raw, &in) != nil {
		return Input{}, blocked
	}
	encoded, err := json.Marshal(in)
	if err != nil || !bytes.Equal(bytes.TrimSpace(raw), encoded) {
		return Input{}, blocked
	}
	return in, nil
}

// Replay publishes synthetic results only in an operator-owned private
// directory. A source claim is not a result. An interrupted claim can be
// resumed by the identical snapshot, never by a replacement history.
func Replay(ctx context.Context, dir, tenant string, pins Pins, src io.Reader) (Result, error) {
	return replay(ctx, dir, tenant, pins, src, publish)
}

type writer func(context.Context, string, string, []byte) error

func replay(ctx context.Context, dir, tenant string, pins Pins, src io.Reader, write writer) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	in, err := Decode(src)
	if err != nil || in.Snapshot.Events == nil || in.Snapshot.Accounts == nil || in.Financial.Accounts == nil || !identifier.MatchString(in.SourceID) || in.Snapshot.Tenant != tenant || Pin(in.Snapshot, in.Financial, in.Business) != pins {
		return Result{}, blocked
	}
	report := Compare(ctx, pins, in.Snapshot, in.Financial, in.Business, nil, nil)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if report.Financial != "unknown" || report.Projection.Tenant != tenant ||
		(report.Business != "unknown" && report.Business != "omitted") {
		return Result{}, blocked
	}
	state, err := os.Lstat(dir)
	if err != nil || !state.IsDir() || state.Mode().Perm() != 0700 {
		return Result{}, blocked
	}
	result := Result{pins, report.Projection, in.Business, report.Unmapped}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > maxBytes {
		return Result{}, blocked
	}
	id := digest([]string{tenant, in.SourceID})[7:]
	if err := write(ctx, dir, id+".source", []byte(pins.Source)); err != nil {
		return Result{}, err
	}
	if err := write(ctx, dir, id+"-"+digest(pins)[7:]+".json", encoded); err != nil {
		return Result{}, err
	}
	return result, nil
}

func publish(ctx context.Context, dir, name string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".stage-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	target := filepath.Join(dir, name)
	if err = os.Link(tmp.Name(), target); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err = parent.Sync(); err != nil {
		return err
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return blocked
	}
	actual, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(actual, data) {
		return blocked
	}
	return nil
}
