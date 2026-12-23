BIN     := bin/inout
DEST    := $(HOME)/.local/bin

# Where the Decisions plugin's checkout is, if there is one.
DECISIONS ?= ../inout-term-plugin-agent-decisions

.PHONY: build decisions install test test-linux lint release

# scripts/build puts the version and source path into bin/inout. The tally
# plugin is its own module, so it's built here.
build:
	scripts/build
	cd plugins/tally && go build -buildvcs=false -o bin/tally .

# decisions builds the Decisions plugin when its folder is there, so an
# install never leaves a new InOut with an old plugin.
decisions:
	@if [ -d "$(DECISIONS)" ]; then \
		echo "Building the Decisions plugin in $(DECISIONS)"; \
		$(MAKE) -C "$(DECISIONS)" build || { echo "The Decisions plugin didn't build, so nothing was installed." >&2; exit 1; }; \
	fi

# install puts the build in ~/.local/bin, then has any running server
# swapped for it. Tabs keep running.
install: decisions build
	mkdir -p $(DEST)
	rm -f $(DEST)/inout
	install -m 755 $(BIN) $(DEST)/inout
	$(DEST)/inout restart

# scripts/test runs at low priority and takes turns with other full runs.
test:
	scripts/test

test-linux:
	scripts/test-linux.sh

lint:
	go vet -buildvcs=false ./...
	cd plugins/tally && go vet -buildvcs=false ./...

# BUMP (patch, minor or major) and SKIP_TESTS=1 are read by scripts/release
# from the environment, so they're exported. DRY_RUN=1 passes --dry-run.
export BUMP SKIP_TESTS

release:
	scripts/release $(if $(filter 1,$(DRY_RUN)),--dry-run)
