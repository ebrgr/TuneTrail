package card

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"
)

// Production limits. A page requests three images at once, so some of them wait for
// one of the two active renderings instead of failing.
const (
	MaxActive  = 2
	MaxWaiting = 6
	Timeout    = 20 * time.Second
	MaxOutput  = 8 << 20
)

var (
	// ErrBusy reports that every rendering and waiting slot is taken.
	ErrBusy = errors.New("card rendering is busy")
	// ErrTooLarge reports an image above the output limit.
	ErrTooLarge = errors.New("card image exceeds the size limit")
)

// Gate bounds concurrency, waiting, time and output size of card renderings.
type Gate struct {
	admitted, active chan struct{}
	timeout          time.Duration
	maxOutput        int
}

// NewGate allows active renderings plus waiting queued requests.
func NewGate(active, waiting int, timeout time.Duration, maxOutput int) *Gate {
	return &Gate{make(chan struct{}, active+waiting), make(chan struct{}, active), timeout, maxOutput}
}

// limited stops the encoder as soon as the output passes the limit.
type limited struct {
	bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.Len()+len(p) > l.max {
		return 0, ErrTooLarge
	}
	return l.Buffer.Write(p)
}

// Do runs one rendering and returns its bytes. The timeout includes the wait, and work
// observes it through the context (database reads and the steps of Render).
func (g *Gate) Do(ctx context.Context, work func(context.Context, io.Writer) error) ([]byte, error) {
	select {
	case g.admitted <- struct{}{}:
		defer func() { <-g.admitted }()
	default:
		return nil, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	select {
	case g.active <- struct{}{}:
		defer func() { <-g.active }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out := &limited{max: g.maxOutput}
	if err := work(ctx, out); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
