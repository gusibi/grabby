package sqlite

import (
	"encoding/json"
	"fmt"
	"go-server/internal/domain/item"
	"strings"
)

// Narrow the corpus before applying the library limit. Search headlines and
// summaries so unrelated mentions in a long transcript don't dominate.
func editorialScope(q string, args []any, f item.EditorialFilter) (string, []any) {
	if f.Authors != "" {
		terms := item.Terms(f.Authors)
		for i, name := range terms {
			terms[i] = strings.TrimPrefix(name, "@")
		}
		raw, _ := json.Marshal(terms)
		q += ` AND CASE WHEN json_valid(i.metadata) THEN lower(ltrim(trim(CASE WHEN json_extract(i.metadata,'$.channel_id') IS NOT NULL THEN json_extract(i.metadata,'$.channel') ELSE json_extract(i.metadata,'$.author') END),'@')) IN (SELECT lower(value) FROM json_each(?)) ELSE 0 END`
		args = append(args, string(raw))
	}
	if len(f.Groups) > 0 && len(f.SourceIDs) > 0 {
		groups, _ := json.Marshal(f.Groups)
		sids, _ := json.Marshal(f.SourceIDs)
		q += " AND (s.category IN (SELECT value FROM json_each(?)) OR i.source_id IN (SELECT value FROM json_each(?)))"
		args = append(args, string(groups), string(sids))
	} else if len(f.Groups) > 0 {
		groups, _ := json.Marshal(f.Groups)
		q += " AND s.category IN (SELECT value FROM json_each(?))"
		args = append(args, string(groups))
	} else if len(f.SourceIDs) > 0 {
		sids, _ := json.Marshal(f.SourceIDs)
		q += " AND i.source_id IN (SELECT value FROM json_each(?))"
		args = append(args, string(sids))
	}
	if f.Hours > 0 {
		q += " AND datetime(COALESCE(i.published_at,i.fetched_at)) >= datetime('now',?)"
		args = append(args, fmt.Sprintf("-%d hours", f.Hours))
	}
	for i, text := range []string{f.Include, f.Exclude} {
		terms := item.Terms(text)
		if len(terms) == 0 {
			continue
		}
		raw, _ := json.Marshal(terms)
		q += " AND "
		if i == 1 {
			q += "NOT "
		}
		q += "EXISTS (SELECT 1 FROM json_each(?) term WHERE instr(lower(COALESCE(i.title,'')||' '||COALESCE(i.summary,'')),lower(term.value))>0)"
		args = append(args, string(raw))
	}
	return q, args
}
