package service

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

// A nil refresh filter means all sources. A resource with no upstreams must
// instead use an empty list so a download cannot refresh unrelated resources.
func (v *state) ruleNames() []string {
	names := []string{}
	if !v.doc.Refresh.LocalRulesOnly {
		for _, set := range v.doc.RuleSets {
			if set.URL != "" {
				names = append(names, set.Name)
			}
		}
	}
	return names
}

func (v *state) ruleBodies() map[string]string {
	if v.doc.Refresh.LocalRulesOnly {
		return nil
	}
	bodies := map[string]string{}
	for _, set := range v.doc.RuleSets {
		if set.URL != "" {
			bodies[set.Name] = v.snapshots[set.Name].Body
		}
	}
	return bodies
}

func (s *Service) download(w http.ResponseWriter, r *http.Request, kind string, admin bool) {
	name := r.PathValue("name")
	token := r.URL.Query().Get("token")
	v := s.read()
	if !admin {
		var match int
		if token == "" || s.db.QueryRow("SELECT 1 FROM links WHERE token=? AND kind=? AND name=?", token, kind, name).Scan(&match) != nil {
			fail(w, 401, "链接无效或已删除")
			return
		}
	}
	if !exists(v.doc, kind, name) {
		fail(w, 404, "目标不存在")
		return
	}
	var only []string
	var sub engine.Subscription
	var rule engine.RuleSet
	var src engine.Source
	switch kind {
	case "subscriptions":
		sub = v.doc.Subscriptions[slices.IndexFunc(v.doc.Subscriptions, func(x engine.Subscription) bool { return x.Name == name })]
		only = slices.Clone(sub.Sources)
		if !v.doc.Refresh.LocalRulesOnly {
			for _, section := range v.doc.ForSubscription(sub).Sections {
				for _, r := range section.Routes {
					if r.Set != "" {
						only = append(only, r.Set)
					}
				}
			}
		}
	case "providers":
		src = v.doc.Sources[slices.IndexFunc(v.doc.Sources, func(x engine.Source) bool { return x.Name == name })]
		only = []string{name}
	case "rules":
		rule = v.doc.RuleSets[slices.IndexFunc(v.doc.RuleSets, func(x engine.RuleSet) bool { return x.Name == name })]
		if rule.URL != "" && v.doc.Refresh.LocalRulesOnly {
			fail(w, 503, "请先在设置里启用远程规则")
			return
		}
		only = []string{name}
	case "templates":
		only = v.ruleNames()
	}
	next, err := s.refresh(r.Context(), v, only, false)
	if err != nil && err != storageError || s.read().id != v.id {
		fail(w, 503, "配置有变化，请重试")
		return
	}
	if err == storageError {
		w.Header().Set("X-Mio-Cache", "write-failed")
	}
	var body []byte
	switch kind {
	case "subscriptions":
		body, err = next.render(sub)
	case "providers":
		body, err = engine.Provider(next.doc, src, next.batches(name)[name])
	case "rules":
		body, err = engine.RuleProvider(rule, next.snapshots[name].Body)
	case "templates":
		body, err = engine.Template(next.doc, next.ruleBodies())
	}
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	if kind == "subscriptions" || kind == "providers" {
		if usage := next.snapshots[only[0]].Usage; usage != "" {
			w.Header().Set("Subscription-Userinfo", usage)
		}
	}
	if r.URL.Query().Get("dl") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".yaml"))
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("X-Mio-Version", strconv.FormatInt(v.id, 10))
	if n, err := w.Write(body); err == nil && n == len(body) && token != "" && r.Method == "GET" {
		s.db.Exec("UPDATE links SET used=?,version=? WHERE token=?", time.Now().Unix(), v.id, token)
	}
}
