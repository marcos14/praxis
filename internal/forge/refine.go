package forge

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Refinement of a card (decision 38): when the proposal of a demand of a card is approved, the
// Praxis writes the user story, the requirements and the impacted products at the end of the
// description of the card, and the acceptance criteria at the end of the field of the criteria.
// The fields are HTML written by people: the Praxis never removes nor changes their text. What it
// writes is one block, delimited by two visible lines (refinementStart and refinementEnd), that it
// appends after the text of the field; a new approval replaces that block only while it is still
// the text the Praxis sent (a block a person edited stays, and the new one goes after it). The
// capture of the board and the import leave the block out of the request (StripRefinement).

// The fields of the refinement.
const (
	FieldDescription = "System.Description"
	FieldAcceptance  = "Microsoft.VSTS.Common.AcceptanceCriteria"
)

// The first and the last line of the block of the Praxis, which identify it in the field.
const (
	refinementStart = "Refinamento (Praxis)"
	refinementEnd   = "Fim do refinamento (Praxis)"
)

// BlockSection is a titled part of the block: a text, a list, or both.
type BlockSection struct {
	Title string
	Text  string
	Items []string
}

// Refinement is the block of one field: a note on where it came from, then its sections.
type Refinement struct {
	Note     string
	Sections []BlockSection
}

// escapeLines is a text as HTML: escaped, one line each.
func escapeLines(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, l := range lines {
		lines[i] = html.EscapeString(strings.TrimSpace(l))
	}
	return strings.Join(lines, "<br>")
}

// HTML is the block as written in the field.
func (r Refinement) HTML() string {
	var b strings.Builder
	b.WriteString("<div><hr><p><b>" + refinementStart + "</b></p>")
	if strings.TrimSpace(r.Note) != "" {
		b.WriteString("<p><i>" + escapeLines(r.Note) + "</i></p>")
	}
	for _, s := range r.Sections {
		b.WriteString("<p><b>" + html.EscapeString(s.Title) + "</b></p>")
		if strings.TrimSpace(s.Text) != "" {
			b.WriteString("<p>" + escapeLines(s.Text) + "</p>")
		}
		if len(s.Items) > 0 {
			b.WriteString("<ul>")
			for _, item := range s.Items {
				b.WriteString("<li>" + escapeLines(item) + "</li>")
			}
			b.WriteString("</ul>")
		}
	}
	b.WriteString("<p><i>" + refinementEnd + "</i></p></div>")
	return b.String()
}

// Text is the block as plain text: how the Praxis recognizes its own block in a field, whatever
// the provider does to the markup when it stores it.
func (r Refinement) Text() string { return plainText(r.HTML()) }

// span is a part of a text, from start to end.
type span struct{ start, end int }

// voidTags open no element: they are not closed after the block.
var voidTags = map[string]bool{"hr": true, "br": true, "img": true, "wbr": true}

// tagName is the name of a tag, from its text between < and >.
func tagName(tag string) string {
	name := strings.ToLower(strings.TrimLeft(tag, "/"))
	if cut := strings.IndexFunc(name, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }); cut >= 0 {
		name = name[:cut]
	}
	return name
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// openingTagsBefore walks back from at over the opening tags right before it, never before
// limit: the start of the block. opened counts the ones that are closed after it.
func openingTagsBefore(h string, at, limit int) (start, opened int) {
	start = at
	for {
		i := start
		for i > limit && isSpace(h[i-1]) {
			i--
		}
		if i <= limit || h[i-1] != '>' {
			return start, opened
		}
		lt := strings.LastIndexByte(h[limit:i-1], '<')
		if lt < 0 {
			return start, opened
		}
		lt += limit
		tag := h[lt+1 : i-1]
		name := tagName(tag)
		if strings.HasPrefix(tag, "/") || name == "" || strings.ContainsAny(tag, "<>") {
			return start, opened
		}
		if !voidTags[name] {
			opened++
		}
		start = lt
	}
}

// closingTagsAfter walks forward from at over at most n closing tags: the end of the block.
func closingTagsAfter(h string, at, n int) int {
	end := at
	for ; n > 0; n-- {
		i := end
		for i < len(h) && isSpace(h[i]) {
			i++
		}
		if !strings.HasPrefix(h[i:], "</") {
			return end
		}
		gt := strings.IndexByte(h[i:], '>')
		if gt < 0 {
			return end
		}
		end = i + gt + 1
	}
	return end
}

// refinementBlocks finds the blocks of the Praxis in the HTML of a field: each one goes from the
// opening tags before its first line to the closing tags after its last line. A first line
// without a last one after it is not a block (nothing of it is ever replaced).
func refinementBlocks(h string) []span {
	out := []span{}
	from := 0
	for from < len(h) {
		e := strings.Index(h[from:], refinementEnd)
		if e < 0 {
			break
		}
		e += from
		s := strings.LastIndex(h[from:e], refinementStart)
		if s < 0 {
			from = e + len(refinementEnd)
			continue
		}
		s += from
		start, opened := openingTagsBefore(h, s, from)
		end := closingTagsAfter(h, e+len(refinementEnd), opened)
		out = append(out, span{start, end})
		from = end
	}
	return out
}

// mergeRefinement is the field with block: unchanged when it already holds the same block; with
// the block of the Praxis replaced when it is still one the Praxis sent (sent, as plain text);
// otherwise with the block appended after everything in it. changed says whether it differs.
func mergeRefinement(current, block string, sent []string) (string, bool) {
	want := plainText(block)
	blocks := refinementBlocks(current)
	for _, b := range blocks {
		if plainText(current[b.start:b.end]) == want {
			return current, false
		}
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		if core.Contains(sent, plainText(current[b.start:b.end])) {
			return current[:b.start] + block + current[b.end:], true
		}
	}
	return current + block, true
}

// StripRefinement is the HTML of a field without the blocks of the Praxis: what people wrote,
// which is the request of a card.
func StripRefinement(h string) string {
	blocks := refinementBlocks(h)
	for i := len(blocks) - 1; i >= 0; i-- {
		h = h[:blocks[i].start] + h[blocks[i].end:]
	}
	return h
}

// RefineCard writes the block r in a text field of the card (FieldDescription or
// FieldAcceptance), keeping everything people wrote in it (mergeRefinement); sent are the texts
// of the blocks the Praxis sent to this field before. A field that already holds the block is not
// written. Like every update of a card, it tests the revision it read.
func (c *Client) RefineCard(ctx context.Context, p core.Product, token string, id int, field string, r Refinement, sent []string) (CardRevs, error) {
	base, _, err := CardBase(p)
	if err != nil {
		return CardRevs{}, err
	}
	if !cardFieldName.MatchString(field) {
		return CardRevs{}, fmt.Errorf("campo inválido: %s", field)
	}
	block := r.HTML()
	return c.updateCard(ctx, base, token, id, url.Values{"fields": {field}}, func(w workItem) ([]patchOp, error) {
		current, _ := w.Fields[field].(string)
		value, changed := mergeRefinement(current, block, sent)
		if !changed {
			return nil, nil
		}
		return []patchOp{{Op: "add", Path: "/fields/" + field, Value: value}}, nil
	})
}
