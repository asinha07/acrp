package main

const layout = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · ACRP, the Agentic Commerce Resolution Protocol</title>
<meta name="description" content="{{.Desc}}">
<link rel="canonical" href="{{.Canonical}}">
<link rel="alternate" type="text/markdown" href="{{.Markdown}}">
<meta property="og:type" content="article">
<meta property="og:site_name" content="ACRP">
<meta property="og:title" content="{{.Title}} · ACRP">
<meta property="og:description" content="{{.Desc}}">
<meta property="og:url" content="{{.Canonical}}">
<meta property="og:image" content="https://acrp.dev/og.png">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="{{.Title}} · ACRP">
<meta name="twitter:description" content="{{.Desc}}">
<meta name="twitter:image" content="https://acrp.dev/og.png">
<script type="application/ld+json">{{.LD}}</script>
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Newsreader:opsz,wght@6..72,500;6..72,600&family=IBM+Plex+Sans:wght@400;500;600&family=IBM+Plex+Mono:wght@400;500&display=swap" rel="stylesheet">
<link rel="stylesheet" href="/style.css">
</head>
<body class="doc">
<header class="bar">
  <div class="wrap bar-inner">
    <a class="brand" href="/"><img src="/favicon.svg" alt="" width="24" height="24">ACRP</a>
    <nav>
      <a href="/{{.Version}}/specification/resolution/">Resolution</a>
      <a href="/{{.Version}}/specification/substitution/">Substitution</a>
      <a href="/docs/adopting/">Adopt</a>
      <a href="/roadmap/">Roadmap</a>
      <a class="gh" href="https://github.com/asinha07/acrp">GitHub</a>
    </nav>
  </div>
</header>
<div class="wrap doc-grid">
  <aside class="side">
    <p class="side-label">Specifications</p>
    <ul>{{range .Pages}}{{if eq .Kind "Specification"}}<li><a href="{{.URL}}"{{if eq .URL $.URL}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}{{end}}</ul>
    <p class="side-label">Guides</p>
    <ul>{{range .Pages}}{{if eq .Kind "Guide"}}<li><a href="{{.URL}}"{{if eq .URL $.URL}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}{{end}}</ul>
    {{if .TOC}}<p class="side-label">On this page</p>
    <ul class="toc">{{range .TOC}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ul>{{end}}
  </aside>
  <main class="prose">
    <p class="kicker">{{.Kind}}{{if eq .Kind "Specification"}} · version {{.Version}} · draft{{end}}</p>
    <h1>{{.Title}}</h1>
    {{.Body}}
    <p class="edit"><a href="{{.Source}}">View or propose changes on GitHub</a></p>
  </main>
</div>
<footer class="foot">
  <div class="wrap">ACRP is an open draft, licensed Apache 2.0. Not affiliated with UCP, ACP or their maintainers.</div>
</footer>
</body>
</html>
`
