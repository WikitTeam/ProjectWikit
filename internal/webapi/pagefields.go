package webapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/wikidot"
	"github.com/WikitTeam/ProjectWikit/internal/wikijson"
)

const (
	tailFields     = "fields"
	pageFieldLimit = 500
)

func stringList(list []string) wikijson.Array {
	out := make(wikijson.Array, 0, len(list))
	for _, one := range list {
		out = append(out, one)
	}
	return out
}

// Every field of the site comes back with the rules that place it, because a
// new page's tags are still being chosen while the editor is open.
func (h *Articles) pageFields(r *http.Request, _ *i18n.Localizer, name string) (string, int, error) {
	ctx := r.Context()
	defs, err := h.deps.DB.PageFields(ctx, siteID(ctx))
	if err != nil {
		return "", 0, err
	}
	values := map[string]string{}
	tags := []string{}
	article, err := h.article(r, name)
	switch {
	case errors.Is(err, errNotFound):
	case err != nil:
		return "", 0, err
	default:
		if values, err = h.deps.DB.PageFieldValues(ctx, article.ID); err != nil {
			return "", 0, err
		}
		if tags, err = h.deps.DB.ArticleTags(ctx, article.ID); err != nil {
			return "", 0, err
		}
	}
	list := make(wikijson.Array, 0, len(defs))
	for _, def := range defs {
		list = append(list, wikijson.Object{
			{Key: "key", Value: strings.ToLower(def.Key)},
			{Key: "label", Value: def.Name()},
			{Key: "categories", Value: stringList(def.Categories)},
			{Key: "tags", Value: stringList(def.Tags)},
			{Key: "value", Value: values[strings.ToLower(def.Key)]},
		})
	}
	out, err := wikijson.Marshal(wikijson.Object{{Key: "fields", Value: list}, {Key: "tags", Value: stringList(tags)}})
	return out, http.StatusOK, err
}

func lowerKeys(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[strings.ToLower(strings.TrimSpace(key))] = value
	}
	return out
}

func cleanFieldValue(raw string) string {
	value := strings.Join(strings.Fields(strings.ReplaceAll(raw, " ", " ")), " ")
	if runes := []rune(value); len(runes) > pageFieldLimit {
		value = string(runes[:pageFieldLimit])
	}
	return value
}

func (h *Articles) writePageFields(r *http.Request, article *db.Article, tags []string, sent map[string]string,
	userID *int64, at time.Time) (*db.Revision, error) {

	if len(sent) == 0 {
		return nil, nil
	}
	ctx := r.Context()
	defs, err := h.deps.DB.PageFields(ctx, siteID(ctx))
	if err != nil || len(defs) == 0 {
		return nil, err
	}
	current, err := h.deps.DB.PageFieldValues(ctx, article.ID)
	if err != nil {
		return nil, err
	}
	category, _ := wikidot.Split(article.FullName())
	var changes []db.PageFieldChange
	for _, def := range defs {
		key := strings.ToLower(def.Key)
		raw, ok := sent[key]
		if !ok || !def.AppliesTo(category, tags) {
			continue
		}
		value := cleanFieldValue(raw)
		if value != current[key] {
			changes = append(changes, db.PageFieldChange{Field: def, Prev: current[key], Value: value})
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	rev, err := h.deps.DB.SetPageFieldValues(ctx, article.ID, changes, userID, at)
	if err != nil {
		return nil, err
	}
	return &rev, nil
}
