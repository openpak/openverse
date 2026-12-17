package pgkv

import (
	"context"
	"errors"
	"github.com/openpak/openverse/internal/store"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReactionSet(t *testing.T) {
	if len(emojiSet) != 3943 || emojiSet["❤️"] || !emojiSet["👩🏽‍💻"] {
		t.Fatal("unexpected catalog")
	}
	url := os.Getenv("OPENVERSE_TEST_DB")
	if url == "" {
		t.Skip("OPENVERSE_TEST_DB not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const post = "reaction-cap-test"
	s.DeletePostReactions(ctx, post)
	defer s.DeletePostReactions(ctx, post)
	for _, bad := range []string{"", "🔥🔥", "bad", "❤️"} {
		if s.React(ctx, "a", post, "", bad, true) != store.ErrRejected {
			t.Fatal("invalid", bad)
		}
	}
	var wg sync.WaitGroup
	var added atomic.Int32
	for _, emoji := range []rune("😀😁😂😃😄😅😆😇😈😉😊😋😌😍😎😏😐😑😒😓😔😕") {
		wg.Go(func() {
			if err := s.React(ctx, "a", post, "", string(emoji), true); err == nil {
				added.Add(1)
			} else if !errors.Is(err, store.ErrRejected) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if added.Load() != 20 {
		t.Fatal(added.Load())
	}
	page, err := s.Reactions(ctx, "b", []string{post})
	if err != nil || len(page[post].Mine) != 0 || len(page[post].Counts) != 20 {
		t.Fatal(page, err)
	}
	for e := range page[post].Counts {
		for range 2 {
			if err := s.React(ctx, "b", post, "", e, true); err != nil {
				t.Fatal(err)
			}
		}
		page, _ = s.Reactions(ctx, "b", []string{post})
		if page[post].Counts[e] != 2 || !page[post].Mine[e] {
			t.Fatal(page)
		}
		if err = s.EraseReactions(ctx, "b"); err != nil {
			t.Fatal(err)
		}
		page, _ = s.Reactions(ctx, "a", []string{post})
		if page[post].Counts[e] != 1 || !page[post].Mine[e] {
			t.Fatal(page)
		}
		break
	}
}
