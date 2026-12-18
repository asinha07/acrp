package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

// mdURL is where a page's Markdown source is served, for agents and LLMs
// that prefer plain text: /docs/mcp/ -> /docs/mcp.md.
func mdURL(u string) string { return strings.TrimSuffix(u, "/") + ".md" }

// jsonLD describes a page for search engines as a TechArticle.
func jsonLD(p page) template.JS {
	ld := map[string]any{
		"@context":         "https://schema.org",
		"@type":            "TechArticle",
		"headline":         p.Title,
		"description":      p.Desc,
		"url":              site + p.URL,
		"inLanguage":       "en",
		"datePublished":    Version,
		"license":          "https://www.apache.org/licenses/LICENSE-2.0",
		"author":           map[string]any{"@type": "Person", "name": "Aman Sinha", "url": "https://github.com/asinha07"},
		"isPartOf":         map[string]any{"@type": "WebSite", "name": "ACRP", "url": site + "/"},
		"about":            []string{"Agentic commerce", "Returns and refunds", "AI shopping agents", "Universal Commerce Protocol"},
		"isBasedOn":        repo + "/blob/main/" + p.Src,
		"mainEntityOfPage": site + p.URL,
	}
	if p.Kind == "Specification" {
		ld["version"] = Version
	}
	b, _ := json.Marshal(ld)
	return template.JS(b)
}

// writeDiscovery writes sitemap.xml, robots.txt, llms.txt and llms-full.txt.
func writeDiscovery(root, out string) {
	urls := []string{"/"}
	for _, p := range pages {
		urls = append(urls, p.URL)
	}
	var sm strings.Builder
	sm.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, u := range urls {
		fmt.Fprintf(&sm, "  <url><loc>%s%s</loc><lastmod>%s</lastmod></url>\n", site, u, Version)
	}
	sm.WriteString("</urlset>\n")
	write(out, "/sitemap.xml", []byte(sm.String()))

	// Search engines and AI crawlers are all welcome: the point is to be found.
	write(out, "/robots.txt", []byte("User-agent: *\nAllow: /\n\nSitemap: "+site+"/sitemap.xml\n"))

	var l strings.Builder
	l.WriteString(`# ACRP: Agentic Commerce Resolution Protocol

> ACRP is an open draft protocol for what happens after an AI agent buys something. A buyer's agent opens a case about a delivered order (missing item, short weight, damage, wrong item, late or no delivery, an unapproved substitution), the business answers with an offer (full or partial refund, replacement, store credit), and both sides settle it under shared rules with deadlines on every step. A companion extension lets users pre-approve substitutions at checkout. ACRP is written as a Universal Commerce Protocol (UCP) capability, works next to Agentic Commerce Protocol (ACP) checkouts, and never moves money itself. Apache 2.0.

Key facts:

- Capability name: ` + "`dev.acrp.shopping.resolution`" + `; extension name: ` + "`dev.acrp.shopping.substitution`" + `; spec version ` + Version + `
- Case states: requested, info_needed, offered, countered, accepted, fulfilling, settled, rejected, withdrawn, expired, escalated_to_human
- Reference implementation in Go, a 22-check conformance suite, and an MCP server with nine buyer tools (` + "`go install github.com/asinha07/acrp/cmd/acrp-mcp@latest`" + `)
- Source: ` + repo + `

## Specifications
`)
	for _, p := range pages {
		if p.Kind == "Specification" {
			fmt.Fprintf(&l, "- [%s](%s%s): %s\n", p.Title, site, mdURL(p.URL), p.Desc)
		}
	}
	l.WriteString("- [Resolution JSON Schema](" + site + "/" + Version + "/schemas/shopping/resolution.json)\n")
	l.WriteString("- [Substitution JSON Schema](" + site + "/" + Version + "/schemas/shopping/substitution.json)\n\n## Guides\n")
	for _, p := range pages {
		if p.Kind == "Guide" {
			fmt.Fprintf(&l, "- [%s](%s%s): %s\n", p.Title, site, mdURL(p.URL), p.Desc)
		}
	}
	l.WriteString("\n## Optional\n\n- [Full text of every spec and guide](" + site + "/llms-full.txt)\n- [Source code and issues](" + repo + ")\n")
	write(out, "/llms.txt", []byte(l.String()))

	var full strings.Builder
	full.WriteString("# ACRP: Agentic Commerce Resolution Protocol, full text\n\nSource: " + site + "\n")
	for _, p := range pages {
		b, err := os.ReadFile(filepath.Join(root, p.Src))
		must(err)
		fmt.Fprintf(&full, "\n\n---\n\nURL: %s%s\n\n%s", site, p.URL, b)
	}
	write(out, "/llms-full.txt", []byte(full.String()))
}
