package memory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type change struct {
	Kind, Body, Before, Collection string
	ID, Revision                   int64
	Delete, Resolve                bool
	Audience                       []string
}
type preview struct {
	Request
	change
	Expires time.Time
}
type previews struct {
	sync.Mutex
	items map[string]preview
}

func (s *Service) preview(r Request, c change) string {
	p := &s.pending
	p.Lock()
	defer p.Unlock()
	if p.items == nil {
		p.items = make(map[string]preview)
	}

	token := rand.Text()
	const lifetime = 5 * time.Minute
	p.items[token] = preview{r, c, time.Now().Add(lifetime)}
	time.AfterFunc(lifetime, func() { p.Lock(); defer p.Unlock(); delete(p.items, token) })
	if c.ID != 0 {
		action := "修订为 " + c.Body
		if c.Resolve {
			action = "待定事项转为决策：" + c.Body
		}
		if c.Delete {
			action = "删除全部版本"
		}
		return fmt.Sprintf("待确认 #%d v%d · %s · %s\n原文 %s\n5 分钟内发送 /memory confirm %s", c.ID, c.Revision, c.Kind+" · "+c.destination(), action, c.Before, token)
	}
	return fmt.Sprintf("待确认 · %s · %s\n%s\n5 分钟内发送 /memory confirm %s", c.Kind, c.destination(), c.Body, token)
}
func (s *Service) commit(ctx context.Context, r Request, token string) (string, error) {
	p := &s.pending
	p.Lock()
	defer p.Unlock()
	x, ok := p.items[token]
	r.Message = x.Message
	if !ok || r != x.Request || time.Now().After(x.Expires) {
		return "确认已失效。", nil
	}
	tx, err := s.db.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id := x.ID
	if id == 0 {
		audience, _ := json.Marshal(x.Audience)
		res, err := tx.ExecContext(ctx, "INSERT INTO memory_entries(tenant,owner,origin,kind,audience,revision) VALUES(?,?,?,?,?,1)", r.Tenant, r.Project, r.Chat, x.Kind, string(audience))
		if err != nil {
			return "", err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return "", err
		}
		if x.Collection != "" {
			if _, err = tx.ExecContext(ctx, "INSERT INTO memory_publications(entry,collection) VALUES(?,?)", id, x.Collection); err != nil {
				return "", err
			}
		}
	} else {
		q := "UPDATE memory_entries SET revision=revision+1"
		if x.Resolve {
			q = "UPDATE memory_entries SET revision=revision+1, kind='decision'"
		}
		if x.Delete {
			q = "DELETE FROM memory_entries"
		}
		res, e := tx.ExecContext(ctx, q+" WHERE id=? AND revision=? AND tenant=? AND owner=? AND origin=?", id, x.Revision, r.Tenant, r.Project, r.Chat)
		if e != nil {
			return "", e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return "", e
		}
		if n != 1 {
			delete(p.items, token)
			return "版本已变更，请重新查看。", nil
		}
	}
	if !x.Delete {
		if _, err = tx.ExecContext(ctx, "INSERT INTO memory_versions(entry,revision,body,source,actor) VALUES(?,?,?,?,?)", id, x.Revision+1, x.Body, x.Message, r.Actor); err != nil {
			return "", err
		}
		if x.Resolve {
			if _, err = tx.ExecContext(ctx, "INSERT INTO memory_resolutions(entry,revision) VALUES(?,?)", id, x.Revision+1); err != nil {
				return "", err
			}
		}
		if err = storeDetails(ctx, tx, id, x.change); err != nil {
			return "", err
		}
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	delete(p.items, token)
	if x.Delete {
		return fmt.Sprintf("已删除 #%d。", id), nil
	}
	if x.Resolve {
		return fmt.Sprintf("已将 #%d 转为决策（v%d）。", id, x.Revision+1), nil
	}
	return fmt.Sprintf("已记录 #%d。", id), nil
}
