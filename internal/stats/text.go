package stats

import (
	"fmt"
	"strings"
)

var kinds = []string{"gifs", "stickers", "clips"}

// Searches sums first-page searches of every kind.
func Searches(m map[string]int) int {
	n := 0
	for _, k := range kinds {
		n += m[Search(k)]
	}
	return n
}

// SentTotal sums chosen results of every kind.
func SentTotal(m map[string]int) int {
	n := 0
	for _, k := range kinds {
		n += m[Sent(k)]
	}
	return n
}

// HTML formats the report for Telegram (parse mode HTML).
func (r *Report) HTML() string {
	var b strings.Builder
	fmt.Fprintf(&b, "<b>Users</b>\n%d total, %d new in 7 days\nActive: %d today, %d in 7 days, %d in 30 days\n\n",
		r.Users, r.New7, r.ActiveToday, r.Active7, r.Active30)

	b.WriteString("<b>Last 7 days / all time</b>\n<pre>")
	row := func(label, metric string) {
		fmt.Fprintf(&b, "%-16s %7d %8d\n", label, r.Last7[metric], r.Total[metric])
	}
	fmt.Fprintf(&b, "%-16s %7d %8d\n", "searches", Searches(r.Last7), Searches(r.Total))
	for _, k := range kinds {
		row("  "+k, Search(k))
	}
	row("recents+trending", Browse)
	row(".t trending", Trending)
	row("next pages", Page)
	row(".j stills", Thumb("jpg"))
	row(".g gif previews", Thumb("gif"))
	row(".m mp4 previews", Thumb("mp4"))
	fmt.Fprintf(&b, "%-16s %7d %8d\n", "sent", SentTotal(r.Last7), SentTotal(r.Total))
	for _, k := range kinds {
		row("  "+k, Sent(k))
	}
	for _, c := range []struct{ label, typ string }{
		{"in private", "private"}, {"in groups", "group"}, {"in supergroups", "supergroup"},
		{"in bot chat", "sender"}, {"in channels", "channel"},
	} {
		row(c.label, Chat(c.typ))
	}
	row("/start", Start)
	row("KLIPY errors", KlipyError)
	b.WriteString("</pre>\n<b>Daily</b>\n<pre>")
	fmt.Fprintf(&b, "%-10s %6s %8s %5s\n", "day", "users", "searches", "sent")
	for _, d := range r.Days {
		fmt.Fprintf(&b, "%-10s %6d %8d %5d\n", d.Day, d.Active, Searches(d.Counts), SentTotal(d.Counts))
	}
	b.WriteString("</pre>")
	return b.String()
}
