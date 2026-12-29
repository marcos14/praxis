package forge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Files of a card (decision 118): the files attached to the work item and the images placed in
// its texts. The import of a card brings them as the attachment of the demand. They are read
// with the token of the product and only from addresses of attachments of work items inside the
// organization registered in the product: the token never goes anywhere else, whatever address
// a person wrote in the card.

// CardFile is one file of a card.
type CardFile struct {
	// Name is the name the file has in the card; an image pasted in a text may have none.
	Name string
	URL  string
	// Size is the bytes the card declares, 0 when it does not say (the images of the texts).
	Size int64
	// Image is the number of the mark "[imagem N]" in the texts of the request; 0 in a file
	// attached to the card.
	Image int
}

var (
	// ErrCardFileOutside: the address is not an attachment of the organization of the product.
	ErrCardFileOutside = errors.New("endereço fora dos anexos da organização do produto")
	// ErrCardFileTooLarge: the file has more bytes than the caller accepts.
	ErrCardFileTooLarge = errors.New("arquivo maior que o espaço do anexo")
)

// cardFileAddress answers the address a file of a card is downloaded from, or ErrCardFileOutside
// when raw is not an attachment of work items of the organization at base: the same scheme and
// host, the path of the organization, then (after the project, when there is one)
// _apis/wit/attachments/<id> and nothing else. The parameters raw carries are dropped.
func cardFileAddress(base, raw string) (string, error) {
	b, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || b.Host == "" {
		return "", ErrCardFileOutside
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Opaque != "" || !strings.EqualFold(u.Scheme, b.Scheme) || !strings.EqualFold(u.Host, b.Host) {
		return "", ErrCardFileOutside
	}
	prefix := b.Path + "/"
	if len(u.Path) <= len(prefix) || !strings.EqualFold(u.Path[:len(prefix)], prefix) {
		return "", ErrCardFileOutside
	}
	rest := strings.Split(u.Path[len(prefix):], "/")
	if len(rest) == 5 {
		// The project, by name or by ID.
		if rest[0] == "" || rest[0] == "." || rest[0] == ".." || strings.HasPrefix(rest[0], "_") {
			return "", ErrCardFileOutside
		}
		rest = rest[1:]
	}
	if len(rest) != 4 || !strings.EqualFold(rest[0], "_apis") || !strings.EqualFold(rest[1], "wit") || !strings.EqualFold(rest[2], "attachments") {
		return "", ErrCardFileOutside
	}
	if id := rest[3]; id == "" || id == "." || id == ".." {
		return "", ErrCardFileOutside
	}
	u.RawQuery, u.Fragment = "api-version=7.1", ""
	return u.String(), nil
}

var htmlSrc = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// cardImages numbers the images of the texts of one card that the import can bring.
type cardImages struct {
	base  string
	files []CardFile
	seen  map[string]int
}

// mark is the mark an image leaves in the text of the request: "[imagem N]" when it is an
// attachment of the organization, N being its place in files (the same image twice has one
// number); "[imagem]" for any other (an address elsewhere, data inside the tag), which the
// import does not bring.
func (c *cardImages) mark(tag string) string {
	m := htmlSrc.FindStringSubmatch(tag)
	if m == nil {
		return "[imagem]"
	}
	raw := html.UnescapeString(m[1] + m[2])
	address, err := cardFileAddress(c.base, raw)
	if err != nil {
		return "[imagem]"
	}
	if n := c.seen[address]; n > 0 {
		return "[imagem " + strconv.Itoa(n) + "]"
	}
	name := ""
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil {
		name = u.Query().Get("fileName")
	}
	if c.seen == nil {
		c.seen = map[string]int{}
	}
	n := len(c.files) + 1
	c.files = append(c.files, CardFile{Name: name, URL: address, Image: n})
	c.seen[address] = n
	return "[imagem " + strconv.Itoa(n) + "]"
}

// CardAttachments lists the files attached to card id of the product (the relations
// AttachedFile of the work item), in the order of the card. It is a call of its own, so that a
// provider that refuses it costs the files and not the import.
func (c *Client) CardAttachments(ctx context.Context, p core.Product, token string, id int) ([]CardFile, error) {
	base, _, err := CardBase(p)
	if err != nil {
		return nil, err
	}
	var item struct {
		Relations []struct {
			Rel        string         `json:"rel"`
			URL        string         `json:"url"`
			Attributes map[string]any `json:"attributes"`
		} `json:"relations"`
	}
	if err := c.azure(ctx, "GET", base+"/_apis/wit/workitems/"+strconv.Itoa(id)+"?$expand=relations&api-version=7.1", token, nil, &item); err != nil {
		return nil, err
	}
	files := []CardFile{}
	for _, r := range item.Relations {
		if r.Rel != "AttachedFile" || strings.TrimSpace(r.URL) == "" {
			continue
		}
		name, _ := r.Attributes["name"].(string)
		size, _ := r.Attributes["resourceSize"].(float64)
		files = append(files, CardFile{Name: strings.TrimSpace(name), URL: strings.TrimSpace(r.URL), Size: int64(size)})
	}
	return files, nil
}

// DownloadCardFile writes a file of a card of the product into w and answers its bytes. A file
// with more than max bytes stops with ErrCardFileTooLarge; an address that is not an attachment
// of the organization of the product is refused with ErrCardFileOutside before any call. The
// time is the one of ctx.
func (c *Client) DownloadCardFile(ctx context.Context, p core.Product, token string, f CardFile, w io.Writer, max int64) (int64, error) {
	base, _, err := CardBase(p)
	if err != nil {
		return 0, err
	}
	address, err := cardFileAddress(base, f.URL)
	if err != nil {
		return 0, err
	}
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return 0, err
	}
	r.Header.Set("Accept", "application/octet-stream")
	r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(":"+token)))
	// A download takes the time its caller gives, not the 30 s of the calls of the API; a
	// redirect is refused all the same.
	client := *c.HTTP
	client.Timeout = 0
	resp, err := client.Do(r)
	if err != nil {
		if errors.Is(err, errRedirect) {
			return 0, fmt.Errorf("o Azure DevOps não aceitou o token do produto (%w)", errRedirect)
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("o Azure DevOps não respondeu ao pedido do arquivo")
	}
	defer resp.Body.Close()
	// 203 is the sign-in page Azure DevOps answers to a token it does not accept.
	if resp.StatusCode != http.StatusOK {
		return 0, &apiError{provider: "azure", status: resp.StatusCode}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, max+1))
	switch {
	case n > max:
		return n, ErrCardFileTooLarge
	case err != nil && ctx.Err() != nil:
		return n, ctx.Err()
	case err != nil:
		return n, errors.New("o envio do arquivo pelo Azure DevOps foi interrompido")
	}
	return n, nil
}
