package out

import (
	"context"
	"strconv"
)

// HandMade is written by hand: the engine returns a string.
func (a engQuerier) HandMade(ctx context.Context) (int64, error) {
	s, err := a.q.HandMade(ctx)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}
