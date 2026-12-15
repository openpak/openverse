package pgkv

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"github.com/openpak/openverse/internal/store"
	"strings"
)

// Unicode Emoji 17.0, fully qualified sequences. See UNICODE-LICENSE.txt.
//
//go:embed emoji.txt
var emojiData string
var emojiSet = func() map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields(emojiData) {
		m[e] = true
	}
	delete(m, "❤️") // Hearts are always handled by the console empathy API.
	return m
}()

type Summary struct {
	Counts map[string]int  `json:"counts"`
	Mine   map[string]bool `json:"mine"`
}

func actor(account string) []byte {
	h := sha256.Sum256([]byte("openverse-reaction:" + account))
	return h[:]
}

// One aggregate query per visible page. Never return another player's key.
func (s *Store) Reactions(ctx context.Context, account string, ids []string) (map[string]Summary, error) {
	out := map[string]Summary{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT post,emoji,count(*),bool_or(actor=$2)
 FROM openverse_reactions WHERE post=ANY($1) GROUP BY post,emoji ORDER BY post,emoji`, ids, actor(account))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, e string
		var count int
		var mine bool
		if err := rows.Scan(&id, &e, &count, &mine); err != nil {
			return nil, err
		}
		item := out[id]
		if item.Counts == nil {
			item = Summary{map[string]int{}, map[string]bool{}}
		}
		item.Counts[e] = count
		if mine {
			item.Mine[e] = true
		}
		out[id] = item
	}
	return out, rows.Err()
}

func (s *Store) React(ctx context.Context, account, post, root, emoji string, add bool) error {
	if account == "" || post == "" || !emojiSet[emoji] {
		return store.ErrRejected
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,468))`, post); err != nil {
		return err
	}
	if add {
		var ok bool
		err = tx.QueryRow(ctx, `SELECT count(DISTINCT emoji)<20 OR count(*) FILTER(WHERE emoji=$2)>0 FROM openverse_reactions WHERE post=$1`, post, emoji).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return store.ErrRejected
		}
		_, err = tx.Exec(ctx, `INSERT INTO openverse_reactions(post,root,actor,emoji) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, post, root, actor(account), emoji)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM openverse_reactions WHERE post=$1 AND actor=$2 AND emoji=$3`, post, actor(account), emoji)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) EraseReactions(ctx context.Context, account string) error {
	if account == "" {
		return errors.New("missing account")
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM openverse_reactions WHERE actor=$1`, actor(account))
	return err
}
func (s *Store) DeletePostReactions(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM openverse_reactions WHERE post=$1 OR root=$1`, id)
	return err
}
