# Makefile for git-clone installs: git clone, then make install.
#
# Targets:
#   build      compile ./cmd/agi into $(OUT) (default)
#   install    build, then install agi into $(DESTDIR)$(BINDIR) with the
#              agent-config and model-ladder aliases (symlinks; hard links when
#              EXE is set, because ln -s in Git Bash on Windows copies the file)
#   uninstall  remove agi and the aliases that link to it
#   test       go vet and go test over every package
#   cross-build  build agi (and agi-hook-shim for windows) for every release
#              target into $(CROSS_DIR)/<os>_<arch>, with CGO_ENABLED=0
#   check-pure-go  fail when a cgo sqlite driver is in the module graph or the
#              build graph of any release target
#   clean      remove the build output $(OUT) and $(CROSS_DIR)
#
# Variables, all overridable on the command line or in the environment:
#   GO       go tool to run (default go)
#   PREFIX   install prefix (default $(HOME)/.local)
#   BINDIR   directory for the binary (default $(PREFIX)/bin)
#   DESTDIR  staging root prepended to BINDIR (default empty)
#   EXE      binary suffix: .exe when OS=Windows_NT (Git Bash on Windows),
#            empty elsewhere
#   OUT      build output path (default agi$(EXE))
#   VERSION  version stamped into the binary; defaults to the nearest git tag
#            (bare when HEAD is the tag and the tree is clean, otherwise
#            <tag>+<commits>.g<sha>[.dirty]). Empty keeps the dev version, so
#            make VERSION= forces a dev build.
#   LINE     release line that build (and install) stamp into the binary. This
#            is the gueyp branch: gueyp (default) is the only value, and its
#            code is the gueyp line whatever is stamped; cross-build does not
#            stamp it
#   CROSS_DIR  cross-build output root (default dist/cross)
#   PURE_GO_PKGS  packages whose build graph check-pure-go inspects (default ./...)

GO ?= go
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
DESTDIR ?=
EXE ?= $(if $(filter Windows_NT,$(OS)),.exe,)
OUT ?= agi$(EXE)
VERSION ?= $(shell (git describe --tags --long --match 'v[0-9]*' --dirty=.dirty 2>/dev/null) | sed -n 's/^v\(.*\)-0-g[0-9a-f]*$$/\1/p; s/^v\(.*\)-\([0-9][0-9]*\)-g\([0-9a-f]*\)\(.*\)$$/\1+\2.g\3\4/p')
CROSS_DIR ?= dist/cross
PURE_GO_PKGS ?= ./...

LINE ?= gueyp

VERSION_PKG = github.com/elvisgastelum/agent-config/internal/version
ALIASES = agent-config model-ladder
# The GOOS/GOARCH pairs of the agi build in .goreleaser.yaml.
RELEASE_TARGETS = linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
# cgo sqlite drivers; the plan store uses modernc.org/sqlite, which is pure Go.
CGO_SQLITE_MODULES = github.com/mattn/go-sqlite3 crawshaw.io/sqlite zombiezen.com/go/sqlite github.com/gwenn/gosqlite github.com/mxk/go-sqlite

.PHONY: build install uninstall test clean cross-build check-pure-go

build:
	@ver='$(VERSION)'; line='$(LINE)'; flags='-s -w'; \
	case "$$line" in ''|gueyp) ;; *) echo "LINE must be gueyp on the gueyp branch, got $$line" >&2; exit 1;; esac; \
	if [ -n "$$ver" ]; then flags="$$flags -X $(VERSION_PKG).Version=$$ver"; fi; \
	if [ -n "$$line" ]; then flags="$$flags -X $(VERSION_PKG).Line=$$line"; fi; \
	echo "building agi $${ver:-dev} (line gueyp)"; \
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$$flags" -o "$(OUT)" ./cmd/agi

ifeq ($(EXE),)

install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 "$(OUT)" "$(DESTDIR)$(BINDIR)/agi$(EXE)"
	@for name in $(ALIASES); do \
		link="$(DESTDIR)$(BINDIR)/$$name$(EXE)"; \
		ours=0; \
		if [ ! -e "$$link" ] && [ ! -L "$$link" ]; then \
			ours=1; \
		elif [ -L "$$link" ]; then \
			target=$$(ls -l "$$link" | sed 's/.* -> //'); \
			if [ "$$target" = agi$(EXE) ] || [ "$$target" = "$(BINDIR)/agi$(EXE)" ]; then ours=1; fi; \
		fi; \
		if [ "$$ours" = 1 ]; then \
			rm -f "$$link" && ln -s agi$(EXE) "$$link" || exit 1; \
		else \
			echo "warning: $$link exists and is not a link to agi; left it in place" >&2; \
		fi; \
	done
	@echo "installed agi and its aliases ($(ALIASES)) in $(DESTDIR)$(BINDIR)"

uninstall:
	@for name in $(ALIASES); do \
		link="$(DESTDIR)$(BINDIR)/$$name$(EXE)"; \
		if [ -L "$$link" ]; then \
			target=$$(ls -l "$$link" | sed 's/.* -> //'); \
			if [ "$$target" = agi$(EXE) ] || [ "$$target" = "$(BINDIR)/agi$(EXE)" ]; then rm -f "$$link"; fi; \
		fi; \
	done
	@rm -f "$(DESTDIR)$(BINDIR)/agi$(EXE)"
	@echo "removed agi and its aliases from $(DESTDIR)$(BINDIR)"

else

# Windows: ln -s copies the file under Git Bash, so aliases are hard links.
# Ownership is decided before agi$(EXE) is replaced, while an alias that is a
# hard link still matches the installed binary.
install: build
	install -d "$(DESTDIR)$(BINDIR)"
	@installed="$(DESTDIR)$(BINDIR)/agi$(EXE)"; \
	owned=" "; \
	for name in $(ALIASES); do \
		link="$(DESTDIR)$(BINDIR)/$$name$(EXE)"; \
		if [ ! -e "$$link" ] && [ ! -L "$$link" ]; then \
			owned="$$owned$$name "; \
		elif [ -L "$$link" ]; then \
			target=$$(ls -l "$$link" | sed 's/.* -> //'); \
			if [ "$$target" = agi$(EXE) ] || [ "$$target" = "$(BINDIR)/agi$(EXE)" ]; then owned="$$owned$$name "; fi; \
		elif [ "$$link" -ef "$$installed" ]; then \
			owned="$$owned$$name "; \
		fi; \
	done; \
	install -m 0755 "$(OUT)" "$$installed" || exit 1; \
	for name in $(ALIASES); do \
		link="$(DESTDIR)$(BINDIR)/$$name$(EXE)"; \
		case "$$owned" in \
		*" $$name "*) rm -f "$$link" && ln -f "$$installed" "$$link" || exit 1;; \
		*) echo "warning: $$link exists and is not a link to agi; left it in place" >&2;; \
		esac; \
	done
	@echo "installed agi and its aliases ($(ALIASES)) in $(DESTDIR)$(BINDIR)"

uninstall:
	@installed="$(DESTDIR)$(BINDIR)/agi$(EXE)"; \
	for name in $(ALIASES); do \
		link="$(DESTDIR)$(BINDIR)/$$name$(EXE)"; \
		if [ -L "$$link" ]; then \
			target=$$(ls -l "$$link" | sed 's/.* -> //'); \
			if [ "$$target" = agi$(EXE) ] || [ "$$target" = "$(BINDIR)/agi$(EXE)" ]; then rm -f "$$link"; fi; \
		elif [ -e "$$link" ] && [ "$$link" -ef "$$installed" ]; then \
			rm -f "$$link"; \
		fi; \
	done; \
	rm -f "$$installed"
	@echo "removed agi and its aliases from $(DESTDIR)$(BINDIR)"

endif

test:
	$(GO) vet ./...
	$(GO) test ./...

cross-build:
	@ver='$(VERSION)'; flags='-s -w'; \
	if [ -n "$$ver" ]; then flags="$$flags -X $(VERSION_PKG).Version=$$ver"; fi; \
	for target in $(RELEASE_TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		ext=; if [ "$$os" = windows ]; then ext=.exe; fi; \
		dir="$(CROSS_DIR)/$${os}_$$arch"; \
		echo "cross-build $$target"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "$$flags" -o "$$dir/agi$$ext" ./cmd/agi || exit 1; \
		if [ "$$os" = windows ]; then \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "-s -w" -o "$$dir/agi-hook-shim.exe" ./cmd/agi-hook-shim || exit 1; \
		fi; \
	done

check-pure-go:
	@bad=0; \
	mods=$$($(GO) list -m -f '{{.Path}}' all) || exit 1; \
	pkgs=; \
	for target in $(RELEASE_TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		out=$$(CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) list -deps $(PURE_GO_PKGS)) || exit 1; \
		pkgs=$$(printf '%s\n%s\n' "$$pkgs" "$$out"); \
	done; \
	pkgs=$$(printf '%s\n' "$$pkgs" | sort -u); \
	for m in $$mods; do \
		case "$$m" in \
		*/go-sqlite3) echo "check-pure-go: cgo sqlite module in the module graph: $$m" >&2; bad=1; continue;; \
		esac; \
		for d in $(CGO_SQLITE_MODULES); do \
			if [ "$$m" = "$$d" ]; then echo "check-pure-go: cgo sqlite module in the module graph: $$m" >&2; bad=1; fi; \
		done; \
	done; \
	for p in $$pkgs; do \
		[ -n "$$p" ] || continue; \
		for d in $(CGO_SQLITE_MODULES); do \
			case "$$p" in \
			"$$d"|"$$d"/*) echo "check-pure-go: cgo sqlite package in the build graph: $$p" >&2; bad=1; continue 2;; \
			esac; \
		done; \
		case "$$p" in \
		*/go-sqlite3|*/go-sqlite3/*) echo "check-pure-go: cgo sqlite package in the build graph: $$p" >&2; bad=1; continue;; \
		esac; \
		if printf '%s\n' "$$p" | grep -qi sqlite; then \
			case "$$p" in \
			modernc.org/sqlite|modernc.org/sqlite/lib|modernc.org/sqlite/vtab) ;; \
			*) echo "check-pure-go: unexpected sqlite package in the build graph: $$p" >&2; bad=1;; \
			esac; \
		fi; \
	done; \
	if [ "$$bad" -ne 0 ]; then exit 1; fi; \
	echo "check-pure-go: OK, no cgo sqlite driver in the module or build graph"

clean:
	rm -f "$(OUT)"
	rm -rf "$(CROSS_DIR)"
