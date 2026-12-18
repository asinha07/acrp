.PHONY: test conform build site

test:
	go vet ./...
	go test ./...

build:
	go build -o bin/ ./cmd/...

# Start a sandbox reference merchant, run the conformance suite, stop it.
conform: build
	@./bin/refmerchant -sandbox -addr 127.0.0.1:18080 >/dev/null 2>&1 & echo $$! > .refmerchant.pid; \
	sleep 1; \
	./bin/acrp-conform -base http://127.0.0.1:18080 -webhook-listen 127.0.0.1:19099 -webhook-url http://127.0.0.1:19099/acrp; \
	status=$$?; kill `cat .refmerchant.pid`; rm -f .refmerchant.pid; exit $$status

# Rebuild the acrp.dev site into site/public from the specs and docs.
site:
	cd site/gen && go run . ../..
