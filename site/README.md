# acrp.dev

The project website: a landing page, the two specs and the guides rendered from the repo's Markdown, and the JSON Schemas at the URLs the specs point to.

## Edit

- Landing page, styles and icons: `static/`.
- Specs and guides: edit the Markdown in `spec/` and `docs/`, never the generated HTML.

Then rebuild and commit `public/`:

```sh
make site
```

The live site picks up `main` within about 10 minutes.

## How it is served

A host clones this repo (sparse: `site/` only) to `/opt/acrp-site` and runs:

- `deploy/docker-compose.yml`: an `nginx:alpine` container serving `public/` read-only on the reverse proxy's Docker network. TLS and the domain are handled by the proxy (Nginx Proxy Manager, forwarding to `acrp-site:80`).
- `deploy/acrp-site-pull.timer`: a systemd timer that runs `git pull --ff-only` every 10 minutes.

Set up a new host:

```sh
git clone --filter=blob:none --sparse https://github.com/asinha07/acrp /opt/acrp-site
git -C /opt/acrp-site sparse-checkout set site
cd /opt/acrp-site/site/deploy && PROXY_NETWORK=<your proxy network> docker compose up -d
cp acrp-site-pull.service acrp-site-pull.timer /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now acrp-site-pull.timer
```
