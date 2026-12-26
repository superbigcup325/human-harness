package memory

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const structuredSchema = `
CREATE TABLE IF NOT EXISTS memory_expiry(
 entry INTEGER NOT NULL, revision INTEGER NOT NULL, last_day TEXT NOT NULL,
 PRIMARY KEY(entry,revision),
 FOREIGN KEY(entry,revision) REFERENCES memory_versions(entry,revision) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS memory_data(
 entry INTEGER NOT NULL, revision INTEGER NOT NULL, metric TEXT NOT NULL, unit TEXT NOT NULL, observed TEXT NOT NULL, amount TEXT NOT NULL,
 PRIMARY KEY(entry,revision),
 FOREIGN KEY(entry,revision) REFERENCES memory_versions(entry,revision) ON DELETE CASCADE);
CREATE INDEX IF NOT EXISTS memory_metric ON memory_data(metric,unit,observed);
CREATE TABLE IF NOT EXISTS memory_items(
 entry INTEGER NOT NULL, revision INTEGER NOT NULL, checklist TEXT NOT NULL, status TEXT NOT NULL,
 PRIMARY KEY(entry,revision),
 FOREIGN KEY(entry,revision) REFERENCES memory_versions(entry,revision) ON DELETE CASCADE);
CREATE INDEX IF NOT EXISTS memory_checklist ON memory_items(checklist,status);
`

type item struct{ list, status string }

func parseItem(body string) (item, bool) {
	list, rest := split(body)
	status, text := split(rest)
	return item{list, status}, list != "" && (status == "todo" || status == "done") && text != ""
}
func storeDetails(ctx context.Context, tx *sql.Tx, id int64, c change) error {
	switch c.Kind {
	case "knowledge", "decision":
		if day, _ := expiry(c.Body); day != "" {
			_, err := tx.ExecContext(ctx, "INSERT INTO memory_expiry VALUES(?,?,?)", id, c.Revision+1, day)
			return err
		}
	case "data":
		fields, _ := parseSnapshot(c.Body)
		_, err := tx.ExecContext(ctx, "INSERT INTO memory_data VALUES(?,?,?,?,?,?)", id, c.Revision+1, fields[0], fields[1], fields[2], fields[3])
		return err
	case "item":
		i, _ := parseItem(c.Body)
		_, err := tx.ExecContext(ctx, "INSERT INTO memory_items VALUES(?,?,?,?)", id, c.Revision+1, i.list, i.status)
		return err
	}
	return nil
}

func (s *Service) items(ctx context.Context, r Request, arg string) (string, error) {
	name, rest := split(arg)
	status, cursor := split(rest)
	if status == "" {
		status = "all"
	}
	if cursor == "" {
		cursor = "0"
	}
	after, err := strconv.ParseInt(cursor, 10, 64)
	if err != nil || after < 0 || name == "" || status != "all" && status != "todo" && status != "done" {
		return "用法：items 清单名 [todo|done|all] [上页末编号]", nil
	}
	// Count before applying the cursor so page boundaries never change the totals.
	q := `WITH visible AS (SELECT e.id,e.revision,v.body,v.source` + current + ` AND e.kind='item'),
 summary AS (SELECT id,v.revision,body,source,status,count(*) OVER() total,
 sum(CASE WHEN ?='all' OR status=? THEN 1 ELSE 0 END) OVER() matched
 FROM visible v JOIN memory_items i ON i.entry=v.id AND i.revision=v.revision WHERE checklist=?)
 SELECT id,revision,body,source,total,matched,status FROM summary WHERE id>? ORDER BY id`
	rows, err := s.db.DB.QueryContext(ctx, q, r.Tenant, s.allowed(r), scope(r), status, status, name, after)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	var total, count, last int64
	for rows.Next() {
		var id, rev int64
		var body, ref, state string
		if err = rows.Scan(&id, &rev, &body, &ref, &total, &count, &state); err != nil {
			return "", err
		}
		if status != "all" && status != state {
			continue
		}
		if len(lines) == pageSize {
			lines = append(lines, fmt.Sprintf("下一页：items %s %s %d", name, status, last))
			break
		}
		last = id
		lines = append(lines, fmt.Sprintf("#%d v%d · %s · 来源 %s", id, rev, body, ref))
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if total == 0 {
		return unavailable, nil
	}
	return fmt.Sprintf("%s · %s %d/%d\n%s", name, status, count, total, strings.Join(lines, "\n")), nil
}

// Preserve the original decimal precision. These are dated observations, never live values.
var decimal = regexp.MustCompile("^-?[0-9]+([.][0-9]+)?$")

func parseSnapshot(body string) ([]string, bool) {
	fields := strings.Fields(body)
	if len(fields) != 4 {
		return nil, false
	}
	_, err := time.Parse(time.DateOnly, fields[2])
	return fields, err == nil && decimal.MatchString(fields[3])
}
func (s *Service) data(ctx context.Context, r Request, arg string) (string, error) {
	fields, ok := parseSnapshot(arg + " 0")
	if !ok {
		return "用法：data 指标 单位 YYYY-MM-DD", nil
	}
	q := `WITH visible AS (SELECT e.id,e.revision,v.source` + current + ` AND e.kind='data')
 SELECT id,v.revision,source,amount,count(*) OVER() FROM visible v
 JOIN memory_data d ON d.entry=v.id AND d.revision=v.revision
 WHERE metric=? AND unit=? AND observed=? ORDER BY id DESC LIMIT ?`
	rows, err := s.db.DB.QueryContext(ctx, q, r.Tenant, s.allowed(r), scope(r), fields[0], fields[1], fields[2], pageSize)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var count int
	var lines []string
	for rows.Next() {
		var id, rev int64
		var source, value string
		if err = rows.Scan(&id, &rev, &source, &value, &count); err != nil {
			return "", err
		}
		lines = append(lines, fmt.Sprintf("#%d v%d · %s %s · 来源 %s", id, rev, value, fields[1], source))
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if count == 0 {
		return unavailable, nil
	}
	title := "快照 · " + fields[0] + " · " + fields[2]
	if count > 1 {
		title += fmt.Sprintf(" · 同一口径有 %d 条记录，请核对（显示 %d 条）", count, len(lines))
	}
	return title + "\n" + strings.Join(lines, "\n"), nil
}

// The optional date is inclusive in UTC, matching SQLite date('now').
func expiry(body string) (string, bool) {
	rest, ok := strings.CutPrefix(body, "until ")
	if !ok {
		return "", true
	}
	day, text := split(rest)
	_, err := time.Parse(time.DateOnly, day)
	return day, err == nil && text != ""
}
