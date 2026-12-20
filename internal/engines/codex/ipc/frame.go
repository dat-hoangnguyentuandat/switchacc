package ipc

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
)

const MaxFrameSize = 16 << 20 // 16 MiB

type readResult struct {
	data []byte
	err  error
}

type writeResult struct {
	err error
}

func ReadFrame(r io.Reader) ([]byte, error) {
	var length uint32
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return nil, err
	}
	if length > MaxFrameSize {
		return nil, fmt.Errorf("frame size %d exceeds maximum allowed %d", length, MaxFrameSize)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxFrameSize {
		return fmt.Errorf("payload size %d exceeds maximum allowed %d", len(payload), MaxFrameSize)
	}
	var hdr [4]byte
	binary.LittleEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := io.Copy(w, bytes.NewReader(hdr[:])); err != nil {
		return fmt.Errorf("write length header: %w", err)
	}
	if len(payload) > 0 {
		if _, err := io.Copy(w, bytes.NewReader(payload)); err != nil {
			return fmt.Errorf("write payload: %w", err)
		}
	}
	return nil
}

func ReadFrameContext(ctx context.Context, r io.Reader) ([]byte, error) {
	if ctx == nil {
		return ReadFrame(r)
	}
	ch := make(chan readResult, 1)
	go func() {
		data, err := ReadFrame(r)
		ch <- readResult{data: data, err: err}
	}()
	select {
	case res := <-ch:
		return res.data, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func WriteFrameContext(ctx context.Context, w io.Writer, payload []byte) error {
	if ctx == nil {
		return WriteFrame(w, payload)
	}
	ch := make(chan writeResult, 1)
	go func() {
		ch <- writeResult{err: WriteFrame(w, payload)}
	}()
	select {
	case res := <-ch:
		return res.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
