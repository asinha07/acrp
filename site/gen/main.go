// Command gen builds the acrp.dev static site from the repo's Markdown: the
// two specs, the docs and the JSON Schemas, laid out at the URLs the specs
// and profiles point to. Run it from the repo root:
//
//	go run ./site/gen   (or: make site)
//
// Output goes to site/public, which is committed and served as-is.
package main

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Version is the spec version the site publishes.
const Version = "2026-12-18"

const (
	repo = "https://github.com/asinha07/acrp"
	site = "https://acrp.dev"
)

type page struct {
	Src   string // repo-relative Markdown source
	URL   string // site path, ending in /
	Title string
	Kind  string // "Specification" or "Guide"
	Desc  string // meta description, under about 160 characters
}

var pages = []page{
	{"spec/resolution.md", "/" + Version + "/specification/resolution/", "Resolution capability", "Specification",
		"How a buyer's AI agent and a business open, negotiate and settle returns, refunds, replacements and store credit after an agentic commerce order."},
	{"spec/substitution.md", "/" + Version + "/specification/substitution/", "Substitution tolerance extension", "Specification",
		"Let users pre-approve alternate products, price limits and weight bands at checkout, so AI shopping agents handle grocery substitutions safely."},
	{"docs/adopting.md", "/docs/adopting/", "Adopting ACRP", "Guide",
		"How businesses and AI agent builders adopt ACRP for post-purchase returns and refunds: endpoints, Go library, adapters and conformance."},
	{"docs/conformance.md", "/docs/conformance/", "Conformance", "Guide",
		"22 checks every agentic commerce resolution implementation must pass: transitions, errors, deadlines, auth and signed webhooks."},
	{"docs/mcp.md", "/docs/mcp/", "The MCP server", "Guide",
		"Set up the ACRP MCP server so Claude or any MCP client can resolve returns, refunds and substitutions with merchants for a user."},
	{"docs/acp-mapping.md", "/docs/acp-mapping/", "Using ACRP with ACP", "Guide",
		"How to use ACRP post-purchase resolution next to an Agentic Commerce Protocol (ACP) checkout from OpenAI and Stripe."},
	{"docs/refmerchant-policy.md", "/docs/refmerchant-policy/", "Reference merchant policy", "Guide",
		"Decision rules of the ACRP reference merchant for perishable grocery returns, refunds, late deliveries and substitutions."},
	{"ROADMAP.md", "/roadmap/", "Roadmap", "Guide",
		"ACRP roadmap: aligning with UCP 2026-08-25, testing against real cases, a second implementation and proposals upstream."},
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	out := filepath.Join(root, "site", "public")
	if err := os.RemoveAll(out); err != nil {
		log.Fatal(err)
	}
	must(copyTree(filepath.Join(root, "site", "static"), out))

	bySrc := map[string]string{}
	for _, p := range pages {
		bySrc[p.Src] = p.URL
	}
	tmpl := template.Must(template.New("page").Parse(layout))
	for _, p := range pages {
		src, err := os.ReadFile(filepath.Join(root, p.Src))
		must(err)
		body, toc := render(src, p.Src, bySrc)
		var buf bytes.Buffer
		must(tmpl.Execute(&buf, map[string]any{
			"Title": p.Title, "Kind": p.Kind, "Body": template.HTML(body), "TOC": toc,
			"Source": repo + "/blob/main/" + p.Src, "Version": Version, "Pages": pages, "URL": p.URL,
			"Desc": p.Desc, "Canonical": site + p.URL, "Markdown": mdURL(p.URL), "LD": jsonLD(p),
		}))
		write(out, p.URL+"index.html", buf.Bytes())
		write(out, mdURL(p.URL), src)
		// Unversioned alias for the latest spec.
		if strings.HasPrefix(p.URL, "/"+Version+"/") {
			write(out, strings.TrimPrefix(p.URL, "/"+Version)+"index.html", buf.Bytes())
		}
	}
	for _, s := range []string{"resolution.json", "substitution.json"} {
		b, err := os.ReadFile(filepath.Join(root, "spec", "schemas", s))
		must(err)
		write(out, "/"+Version+"/schemas/shopping/"+s, b)
		write(out, "/schemas/shopping/"+s, b)
	}
	b, err := os.ReadFile(filepath.Join(root, "spec", "profile.example.json"))
	must(err)
	write(out, "/"+Version+"/examples/profile.json", b)
	writeDiscovery(root, out)
	fmt.Println("site built in", out)
}

type heading struct {
	ID, Text string
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID(), parser.WithASTTransformers(util.Prioritized(&linkFixer{}, 100))),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

// render converts one Markdown file, rewriting links between repo files to
// site URLs (or to GitHub for code), and returns its level-2 headings.
func render(src []byte, srcPath string, bySrc map[string]string) (string, []heading) {
	ctx := parser.NewContext()
	ctx.Set(srcKey, srcPath)
	ctx.Set(mapKey, bySrc)
	doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	var toc []heading
	var title ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		if h.Level == 1 && title == nil {
			title = h
			return ast.WalkSkipChildren, nil
		}
		if h.Level == 2 {
			id, _ := h.AttributeString("id")
			toc = append(toc, heading{ID: string(id.([]byte)), Text: plain(h, src)})
		}
		return ast.WalkContinue, nil
	})
	// The page template shows the title, so drop the duplicate H1.
	if title != nil {
		title.Parent().RemoveChild(title.Parent(), title)
	}
	var buf bytes.Buffer
	must(md.Renderer().Render(&buf, src, doc))
	return buf.String(), toc
}

func plain(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(src))
		}
		if t, ok := c.(*ast.String); ok && entering {
			b.Write(t.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

var (
	srcKey = parser.NewContextKey()
	mapKey = parser.NewContextKey()
	mdLink = regexp.MustCompile(`^([^#?]+\.md)(#.*)?$`)
)

type linkFixer struct{}

func (*linkFixer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	srcPath := pc.Get(srcKey).(string)
	bySrc := pc.Get(mapKey).(map[string]string)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		l, ok := n.(*ast.Link)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		dest := string(l.Destination)
		if strings.Contains(dest, "://") || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "mailto:") {
			return ast.WalkContinue, nil
		}
		target := dest
		anchor := ""
		if m := mdLink.FindStringSubmatch(dest); m != nil {
			target, anchor = m[1], m[2]
		}
		resolved := path.Clean(path.Join(path.Dir(srcPath), target))
		if u, ok := bySrc[resolved]; ok {
			l.Destination = []byte(u + anchor)
		} else {
			l.Destination = []byte(repo + "/blob/main/" + resolved + anchor)
		}
		return ast.WalkContinue, nil
	})
}

func write(out, urlPath string, b []byte) {
	p := filepath.Join(out, filepath.FromSlash(strings.TrimPrefix(urlPath, "/")))
	must(os.MkdirAll(filepath.Dir(p), 0o755))
	must(os.WriteFile(p, b, 0o644))
}

func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
