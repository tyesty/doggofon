package server

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
)

func load(db *store.Store, id int64) (store.Session, []store.Event, error) {
	v, err := db.Session(id)
	if err != nil {
		return v, nil, err
	}
	events, err := db.Events(id)
	return v, events, err
}

// summarize sums a session up by the rules people made.
func summarize(db *store.Store, v store.Session, events []store.Event) watch.Summary {
	end := v.End
	if end.IsZero() {
		end = time.Now()
	}
	states, err1 := watch.LoadStates(db)
	names, err2 := db.SessionCameras(v.ID)
	if err := errors.Join(err1, err2); err != nil {
		slog.Error("summary", "err", err)
	}
	return states.Summarize(v.Start, end, watch.Working(v.Start, end, watch.Episodes(events), len(names)))
}

// sentence avoids two full stops after an abbreviation like "Min.".
func sentence(lang, key string, args ...any) string {
	return strings.ReplaceAll(text.Get(lang, key, args...), "..", ".")
}

// headline says in one friendly sentence how it went. Without a clear picture it stays silent:
// what happened during a gap is unknown and must not sound like good news.
func headline(lang string, v store.Session, m watch.Summary) string {
	switch n := m.Sounds.Episodes; {
	case m.Seconds == 0 || m.Unknown*10 > m.Seconds:
		return ""
	case n == 0 && m.Unknown > 0:
		return ""
	case n == 0 && m.Percent >= 90:
		return text.Get(lang, "headline.calm")
	case n == 0:
		return text.Get(lang, "headline.moving")
	case n == 1 && m.Sounds.Seconds <= 60:
		return text.Get(lang, "headline.once", v.Start.Add(time.Duration(m.FirstSound)*time.Second).Local().Format("15:04"))
	case n <= 3 && m.Sounds.Seconds <= 60:
		return text.Get(lang, "headline.few", n)
	}
	return text.Get(lang, "headline.often")
}

// sentences sum a session up, the most important first.
func sentences(lang string, m watch.Summary) []string {
	out := []string{text.Get(lang, "report.percent", m.Percent)}
	if m.FirstSound < 0 {
		// Without signal nobody knows, so silence is only claimed next to the gap below.
		out = append(out, text.Get(lang, "report.none"))
	} else {
		out = append(out, sentence(lang, "report.first", text.Duration(lang, m.FirstSound)))
		var kinds []string
		for _, g := range sound.Groups() {
			if t := m.Totals[g.ID]; g.Dog && t.Episodes > 0 {
				kinds = append(kinds, text.Get(lang, "report.times", text.Sound(lang, g.ID), t.Episodes))
			}
		}
		out = append(out, strings.Join(kinds, ", ")+".")
	}
	switch {
	case m.Settled > 0:
		out = append(out, sentence(lang, "report.settled", text.Duration(lang, m.Settled)))
	case m.Settled < 0 && m.Restless:
		out = append(out, text.Get(lang, "report.restless"))
	}
	if m.Unknown > 0 {
		out = append(out, text.Get(lang, "report.unknown", text.Duration(lang, m.Unknown)))
	}
	return out
}

// reportText is the report people can pass on, for example to a trainer.
func reportText(db *store.Store, lang string, v store.Session, events []store.Event) string {
	m := summarize(db, v, events)
	end := time.Now()
	if !v.End.IsZero() {
		end = v.End
	}
	lines := []string{text.Get(lang, "report.title", text.Duration(lang, m.Seconds))}
	when := text.Get(lang, "report.until", v.Start.Local().Format(text.Get(lang, "report.date")), end.Local().Format("15:04"))
	if v.Name != "" {
		when = v.Name + ", " + when
	}
	lines = append(lines, when)
	if v.Target > 0 {
		lines = append(lines, text.Get(lang, "report.goal", text.Duration(lang, int(v.Target/time.Second))))
	}
	lines = append(lines, "")
	lines = append(lines, sentences(lang, m)...)
	lines = append(lines, sentence(lang, "report.longest", text.Duration(lang, m.LongestCalm)))
	cues := map[string]int{}
	var labels []string
	for _, e := range watch.Bouts(events) {
		if sound.IsDog(e.Kind) {
			for _, c := range e.Before {
				cues[kindName(lang, c.Kind)]++
			}
		}
		for _, l := range e.Labels {
			if !slices.Contains(labels, l) {
				labels = append(labels, l)
			}
		}
	}
	if len(cues) > 0 {
		var list []string
		for _, c := range ranked(cues) {
			list = append(list, text.Get(lang, "report.times", c.Name, c.Count))
		}
		lines = append(lines, text.Get(lang, "report.cues", strings.Join(list, ", ")))
	}
	if len(labels) > 0 {
		lines = append(lines, text.Get(lang, "report.labels", strings.Join(labels, ", ")))
	}
	return strings.Join(lines, "\n")
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, events, err := load(s.db, id)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, map[string]string{"text": reportText(s.db, lang(r), v, events)})
}

// reportNotice words the messages that need the numbers of the session.
func reportNotice(db *store.Store, v watch.Notice, lang string, s store.Session, events []store.Event) push.Message {
	m := summarize(db, s, events)
	title, body := text.Get(lang, "report.title", text.Duration(lang, m.Seconds)), strings.Join(sentences(lang, m), " ")
	aps := map[string]any{"thread-id": "session"}
	if v.Kind == watch.NoticeGoal {
		title, body = text.Get(lang, "push.goal", text.Duration(lang, int(s.Target/time.Second))), text.Get(lang, "push.goalText")
		if m.FirstSound >= 0 {
			body = text.Get(lang, "push.goalSound") + " " + body
		}
		// Somebody is waiting for this.
		aps["sound"], aps["interruption-level"] = "default", "time-sensitive"
	}
	aps["alert"] = map[string]any{"title": title, "body": body}
	return push.Message{Kind: "alert", Payload: map[string]any{"aps": aps, "session": v.Session}}
}
