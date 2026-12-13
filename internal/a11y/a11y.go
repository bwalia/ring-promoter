// Package a11y is Ring Promoter's built-in accessibility check: it fetches a
// ring's page and checks the served HTML against the WCAG 2.2 rules that can
// be judged without a browser (missing alt text, unlabeled form fields,
// nameless links and buttons, no page language, zoom disabled, ...).
//
// It reads the HTML as served, so content a single-page app renders only in
// the browser is not seen. That makes it a floor, not a full audit: a page
// that passes here can still fail a browser-based checker such as axe.
package a11y

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Impact levels, as axe-core names them.
const (
	Critical = "critical"
	Serious  = "serious"
	Moderate = "moderate"
	Minor    = "minor"
)

// Issue is one rule that failed, with how many elements failed it.
type Issue struct {
	Rule   string `json:"rule"`
	Impact string `json:"impact"`
	// WCAG is the success criterion, e.g. "1.1.1".
	WCAG string `json:"wcag"`
	Help string `json:"help"`
	// Count is how many elements failed the rule.
	Count int `json:"count"`
	// Examples are up to three failing elements, abbreviated.
	Examples []string `json:"examples"`
}

// Report is the result of one check.
type Report struct {
	URL       string    `json:"url"`
	CheckedAt time.Time `json:"checked_at"`
	Status    int       `json:"status"`
	// Elements is how many elements were inspected.
	Elements int     `json:"elements"`
	Issues   []Issue `json:"issues"`
	// Blocking counts failing elements of critical and serious impact.
	Blocking int `json:"blocking"`
	// Total counts every failing element.
	Total int    `json:"total"`
	Error string `json:"error,omitempty"`
}

// maxBody caps how much HTML is read.
const maxBody = 4 << 20

// Check fetches url and analyses it. A transport failure or a non-2xx answer
// is returned as an error and recorded in the report.
func Check(ctx context.Context, client *http.Client, url string) (Report, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	rep := Report{URL: url, CheckedAt: time.Now().UTC(), Issues: []Issue{}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("User-Agent", "RingPromoter-a11y/1")
	res, err := client.Do(req)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	defer res.Body.Close()
	rep.Status = res.StatusCode
	if res.StatusCode < 200 || res.StatusCode > 299 {
		err := fmt.Errorf("%s answered %d", url, res.StatusCode)
		rep.Error = err.Error()
		return rep, err
	}
	if ct := res.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		err := fmt.Errorf("%s is %s, not an HTML page", url, ct)
		rep.Error = err.Error()
		return rep, err
	}
	issues, n, err := Analyse(io.LimitReader(res.Body, maxBody))
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	rep.Elements, rep.Issues = n, issues
	for _, is := range issues {
		rep.Total += is.Count
		if is.Impact == Critical || is.Impact == Serious {
			rep.Blocking += is.Count
		}
	}
	return rep, nil
}

type rule struct {
	id, impact, wcag, help string
}

var (
	ruleLang     = rule{"html-has-lang", Serious, "3.1.1", "The <html> element needs a lang attribute so screen readers use the right voice."}
	ruleTitle    = rule{"document-title", Serious, "2.4.2", "The page needs a non-empty <title>."}
	ruleImgAlt   = rule{"image-alt", Critical, "1.1.1", "Images need an alt attribute (alt=\"\" for decorative ones)."}
	ruleInputImg = rule{"input-image-alt", Critical, "1.1.1", "Image buttons need alt text."}
	ruleLink     = rule{"link-name", Serious, "2.4.4", "Links need text a screen reader can announce."}
	ruleButton   = rule{"button-name", Critical, "4.1.2", "Buttons need text a screen reader can announce."}
	ruleLabel    = rule{"label", Critical, "1.3.1", "Form fields need a label."}
	ruleZoom     = rule{"meta-viewport", Critical, "1.4.4", "Do not stop people zooming (user-scalable=no or maximum-scale below 2)."}
	ruleHeading  = rule{"heading-order", Moderate, "1.3.1", "Heading levels should go down one step at a time."}
	ruleEmptyH   = rule{"empty-heading", Minor, "1.3.1", "Headings should have text."}
	ruleFrame    = rule{"frame-title", Serious, "4.1.2", "Frames need a title."}
	ruleDupID    = rule{"duplicate-id-aria", Critical, "4.1.2", "IDs used by labels and ARIA must be unique."}
	ruleOrder    = []rule{ruleImgAlt, ruleInputImg, ruleButton, ruleLabel, ruleZoom, ruleDupID, ruleLang, ruleTitle, ruleLink, ruleFrame, ruleHeading, ruleEmptyH}
)

type collector struct {
	counts   map[string]int
	examples map[string][]string
}

func (c *collector) add(r rule, n *html.Node) {
	c.counts[r.id]++
	if len(c.examples[r.id]) < 3 {
		c.examples[r.id] = append(c.examples[r.id], snippet(n))
	}
}

// Analyse checks an HTML document. It returns the failed rules (most severe
// first) and how many elements it inspected.
func Analyse(r io.Reader) ([]Issue, int, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, 0, fmt.Errorf("parse html: %w", err)
	}
	c := &collector{counts: map[string]int{}, examples: map[string][]string{}}

	var all []*html.Node
	ids := map[string][]*html.Node{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		all = append(all, n)
		if id := attr(n, "id"); id != "" {
			ids[id] = append(ids[id], n)
		}
	})
	if len(all) == 0 {
		return nil, 0, errors.New("no HTML elements found")
	}
	labelled := map[string]bool{}
	referenced := map[string]bool{}
	for _, n := range all {
		if n.DataAtom == atom.Label {
			if f := attr(n, "for"); f != "" {
				labelled[f] = true
				referenced[f] = true
			}
		}
		for _, a := range []string{"aria-labelledby", "aria-describedby", "aria-controls"} {
			for _, id := range strings.Fields(attr(n, a)) {
				referenced[id] = true
			}
		}
	}

	var title *html.Node
	lastHeading := 0
	for _, n := range all {
		if hidden(n) {
			continue
		}
		switch n.DataAtom {
		case atom.Html:
			if strings.TrimSpace(attr(n, "lang")) == "" {
				c.add(ruleLang, n)
			}
		case atom.Title:
			if title == nil && inHead(n) {
				title = n
			}
		case atom.Meta:
			if strings.EqualFold(attr(n, "name"), "viewport") && blocksZoom(attr(n, "content")) {
				c.add(ruleZoom, n)
			}
		case atom.Img:
			if _, ok := attrOK(n, "alt"); !ok && !ariaNamed(n, ids) && attr(n, "role") != "presentation" && attr(n, "role") != "none" {
				c.add(ruleImgAlt, n)
			}
		case atom.A:
			if _, ok := attrOK(n, "href"); ok && accessibleName(n, ids) == "" {
				c.add(ruleLink, n)
			}
		case atom.Button:
			if accessibleName(n, ids) == "" {
				c.add(ruleButton, n)
			}
		case atom.Input:
			switch strings.ToLower(attr(n, "type")) {
			case "hidden":
			case "image":
				if strings.TrimSpace(attr(n, "alt")) == "" && !ariaNamed(n, ids) && strings.TrimSpace(attr(n, "title")) == "" {
					c.add(ruleInputImg, n)
				}
			case "submit", "reset", "button":
				// A missing value falls back to the browser's "Submit"/"Reset";
				// only an explicitly empty value leaves no name.
				if v, ok := attrOK(n, "value"); ok && strings.TrimSpace(v) == "" && !ariaNamed(n, ids) {
					c.add(ruleButton, n)
				}
			default:
				if !fieldLabelled(n, labelled, ids) {
					c.add(ruleLabel, n)
				}
			}
		case atom.Select, atom.Textarea:
			if !fieldLabelled(n, labelled, ids) {
				c.add(ruleLabel, n)
			}
		case atom.Iframe, atom.Frame:
			if strings.TrimSpace(attr(n, "title")) == "" && !ariaNamed(n, ids) {
				c.add(ruleFrame, n)
			}
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			lvl := int(n.Data[1] - '0')
			if lastHeading > 0 && lvl > lastHeading+1 {
				c.add(ruleHeading, n)
			}
			lastHeading = lvl
			if accessibleName(n, ids) == "" {
				c.add(ruleEmptyH, n)
			}
		}
	}
	if title == nil || strings.TrimSpace(text(title)) == "" {
		if title == nil {
			c.counts[ruleTitle.id]++
			c.examples[ruleTitle.id] = []string{"<head> has no <title>"}
		} else {
			c.add(ruleTitle, title)
		}
	}
	for id, nodes := range ids {
		if len(nodes) > 1 && referenced[id] {
			c.add(ruleDupID, nodes[1])
		}
	}

	out := []Issue{}
	for _, r := range ruleOrder {
		if n := c.counts[r.id]; n > 0 {
			out = append(out, Issue{Rule: r.id, Impact: r.impact, WCAG: r.wcag, Help: r.help, Count: n, Examples: c.examples[r.id]})
		}
	}
	return out, len(all), nil
}

func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		walk(ch, fn)
	}
}

func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func attr(n *html.Node, key string) string {
	v, _ := attrOK(n, key)
	return v
}

// hidden reports whether n or an ancestor is removed from the accessibility
// tree (hidden attribute or aria-hidden="true"). Script/template content is
// never rendered either.
func hidden(n *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		if _, ok := attrOK(p, "hidden"); ok {
			return true
		}
		if strings.EqualFold(attr(p, "aria-hidden"), "true") {
			return true
		}
		switch p.DataAtom {
		case atom.Template, atom.Noscript, atom.Script, atom.Style:
			return true
		}
	}
	return false
}

func inHead(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Head {
			return true
		}
		if p.DataAtom == atom.Svg {
			return false
		}
	}
	return false
}

func ariaNamed(n *html.Node, ids map[string][]*html.Node) bool {
	if strings.TrimSpace(attr(n, "aria-label")) != "" {
		return true
	}
	for _, id := range strings.Fields(attr(n, "aria-labelledby")) {
		for _, t := range ids[id] {
			if strings.TrimSpace(text(t)) != "" || strings.TrimSpace(attr(t, "aria-label")) != "" {
				return true
			}
		}
	}
	return false
}

// accessibleName approximates the accessible name of a link, button or
// heading: ARIA, then its visible text, image alt text and SVG titles, then
// its title attribute.
func accessibleName(n *html.Node, ids map[string][]*html.Node) string {
	if ariaNamed(n, ids) {
		return "aria"
	}
	if s := strings.TrimSpace(contentName(n, ids)); s != "" {
		return s
	}
	return strings.TrimSpace(attr(n, "title"))
}

func contentName(n *html.Node, ids map[string][]*html.Node) string {
	var b strings.Builder
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			b.WriteString(ch.Data)
		case html.ElementNode:
			if hidden(ch) {
				continue
			}
			switch ch.DataAtom {
			case atom.Img:
				b.WriteString(attr(ch, "alt"))
			case atom.Svg:
				if ariaNamed(ch, ids) {
					b.WriteString("svg")
				}
				walk(ch, func(t *html.Node) {
					if t.Type == html.ElementNode && t.Data == "title" {
						b.WriteString(text(t))
					}
				})
			default:
				if ariaNamed(ch, ids) {
					b.WriteString(attr(ch, "aria-label"))
				}
				b.WriteString(contentName(ch, ids))
			}
		}
	}
	return b.String()
}

func text(n *html.Node) string {
	var b strings.Builder
	walk(n, func(t *html.Node) {
		if t.Type == html.TextNode {
			b.WriteString(t.Data)
		}
	})
	return b.String()
}

func fieldLabelled(n *html.Node, labelled map[string]bool, ids map[string][]*html.Node) bool {
	if id := attr(n, "id"); id != "" && labelled[id] {
		return true
	}
	if ariaNamed(n, ids) || strings.TrimSpace(attr(n, "title")) != "" {
		return true
	}
	// A placeholder is a weak label, but browsers and axe accept it as the
	// name of last resort; flagging it would bury the real problems.
	if strings.TrimSpace(attr(n, "placeholder")) != "" {
		return true
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Label {
			return true
		}
	}
	return false
}

// blocksZoom reports whether a viewport meta content disables pinch zoom.
func blocksZoom(content string) bool {
	for _, part := range strings.FieldsFunc(strings.ToLower(content), func(r rune) bool { return r == ',' || r == ';' }) {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "user-scalable":
			if v == "no" || v == "0" {
				return true
			}
		case "maximum-scale":
			if f, err := strconv.ParseFloat(v, 64); err == nil && f < 2 {
				return true
			}
		}
	}
	return false
}

// snippet renders an element's opening tag, abbreviated.
func snippet(n *html.Node) string {
	var b strings.Builder
	b.WriteString("<" + n.Data)
	keep := []string{"id", "class", "src", "href", "name", "type", "aria-label", "role"}
	for _, a := range n.Attr {
		if !slices.Contains(keep, strings.ToLower(a.Key)) {
			continue
		}
		v := a.Val
		if len(v) > 40 {
			v = v[:39] + "…"
		}
		fmt.Fprintf(&b, " %s=%q", a.Key, v)
	}
	b.WriteString(">")
	return b.String()
}
