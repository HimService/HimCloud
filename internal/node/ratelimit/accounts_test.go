package ratelimit

import (
	"context"
	"testing"
)

func TestAccountLimits(t *testing.T) {
	var l AccountLimits
	take := func(u, f string) (*Bucket, func()) {
		r, done := l.Acquire(context.Background(), nil, u, f, 1, 1024*1024)
		if done == nil {
			return nil, nil
		}
		return r.(*Reader).bucket, done
	}
	a, end := take("a", "one")
	b, end2 := take("a", "one")
	c, end3 := take("b", "two")
	if a == nil || a != b || a == c {
		t.Fatal("unexpected bucket sharing")
	}
	end()
	if _, ok := take("a", "two"); ok != nil {
		t.Fatal("file limit")
	}
	end2()
	end3()
	if d, finish := take("a", "two"); finish == nil || d != a {
		t.Fatal("slot or rate was reset")
	} else {
		finish()
	}
}
