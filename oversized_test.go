package bazeldebug

import (
	"bufio"
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// childrenReply is a GetChildren reply with more values than one event may hold.
func childrenReply(seq int64) []byte {
	var children []byte
	for range maxEventMessages {
		children = appendBytesField(children, 1, nil)
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(seq))
	return appendBytesField(b, FieldGetChildren, children)
}

// A reply that is too large fails its own request, not the session.
func TestOversizedReplyFailsOnlyItsCall(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	reader := bufio.NewReader(remote)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	call := func(req *DebugRequest) <-chan error {
		result := make(chan error, 1)
		go func() {
			_, err := c.Call(ctx, req)
			result <- err
		}()
		if _, err := ReadDelimitedFrame(reader); err != nil {
			t.Fatal(err)
		}
		return result
	}

	result := call(&DebugRequest{GetChildren: &GetChildrenRequest{ThreadID: 1, ValueID: 2}})
	if err := WriteDelimitedFrame(remote, childrenReply(1)); err != nil {
		t.Fatal(err)
	}
	err := <-result
	if !errors.Is(err, ErrTooManyMessages) || errors.Is(err, ErrMalformedMessage) {
		t.Fatalf("GetChildren error = %v, want ErrTooManyMessages only", err)
	}

	result = call(&DebugRequest{StartDebugging: &StartDebuggingRequest{}})
	sendWire(t, remote, "0802ca0600")
	if err := <-result; err != nil {
		t.Fatalf("call after an oversized reply: %v", err)
	}
}

// An oversized event answers no request, so its state change cannot be skipped.
func TestOversizedEventWithoutSequenceEndsSession(t *testing.T) {
	c, remote := testPipe(t, ClientCallbacks{})
	if err := WriteDelimitedFrame(remote, childrenReply(0)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session left open")
	}
}
