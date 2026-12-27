package memory

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

func (s *Service) history(ctx context.Context, r Request, arg string) (string, error) {
	key, cursor := split(arg)
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id <= 0 {
		return usage, nil
	}
	q := `WITH visible AS (SELECT e.id,e.revision,e.kind,pub.collection` + current + ` AND e.id=?)
 SELECT v.revision,e.revision,CASE WHEN v.revision<resolution.revision THEN 'open' ELSE e.kind END,v.body,v.recorded,
 CASE WHEN e.collection IS NULL THEN v.source ELSE '共享 '||e.collection END,
 coalesce(x.last_day<date('now'),0)
 FROM visible e JOIN memory_versions v ON v.entry=e.id
 LEFT JOIN memory_resolutions resolution ON resolution.entry=e.id
 LEFT JOIN memory_expiry x ON x.entry=v.entry AND x.revision=v.revision
 WHERE v.revision<=e.revision`
	args := []any{r.Tenant, s.allowed(r), scope(r), id}
	if cursor != "" {
		before, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || before <= 0 {
			return usage, nil
		}
		q += " AND v.revision<?"
		args = append(args, before)
	}
	rows, err := s.db.DB.QueryContext(ctx, q+" ORDER BY v.revision DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	var last int64
	for rows.Next() {
		if len(lines) == pageSize {
			prefix := "/memory "
			if r.Direct {
				prefix += r.Project + " "
			}
			lines = append(lines, fmt.Sprintf("更早版本：%shistory %d %d", prefix, id, last))
			break
		}
		var rev, latest int64
		var kind, body, recorded, ref string
		var expired bool
		if err := rows.Scan(&rev, &latest, &kind, &body, &recorded, &ref, &expired); err != nil {
			return "", err
		}
		status := "历史"
		if rev == latest {
			status = "当前"
		}
		if expired {
			status += " · 已过期"
		}
		lines = append(lines, fmt.Sprintf("#%d v%d · %s · %s · %s UTC · 来源 %s\n%s", id, rev, status, kind, recorded, ref, body))
		last = rev
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return unavailable, nil
	}
	return strings.Join(lines, "\n"), nil
}
