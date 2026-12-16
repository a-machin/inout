BIN     := bin/inout
DEST    := $(HOME)/.local/bin

.PHONY: build install test test-linux lint release

# scripts/build puts the version and source path into bin/inout. The tally
# plugin is its own module, so it's built here.
build:
	scripts/build
	cd plugins/tally && go build -o bin/tally .

# install puts the build in ~/.local/bin, then has any running server
# swapped for it. Tabs keep running.
install: build
	mkdir -p $(DEST)
	rm -f $(DEST)/inout
	install -m 755 $(BIN) $(DEST)/inout
	$(DEST)/inout restart

test:
	go test -race -timeout 30m ./...
	go test -race -timeout 30m -tags inouttest ./internal/server/ -run BuiltinRuns
	cd plugins/tally && go test -race -timeout 30m ./...

test-linux:
	scripts/test-linux.sh

lint:
	go vet ./...
	cd plugins/tally && go vet ./...

# BUMP (patch, minor or major) and SKIP_TESTS=1 are read by scripts/release
# from the environment, so they're exported. DRY_RUN=1 passes --dry-run.
export BUMP SKIP_TESTS

release:
	scripts/release $(if $(filter 1,$(DRY_RUN)),--dry-run)
