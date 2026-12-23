# Fireneb Router common commands. Run bare `make` for help.
# Keep this file ASCII-only: GNU Make 4.4.1 on Windows misreads UTF-8 comments.
.DEFAULT_GOAL := help

BINARY    := FirenebRouter
DIST_DIR  := dist
PKG       := .
PLATFORMS := windows/amd64 linux/amd64 darwin/amd64 darwin/arm64
EXT       := $(if $(filter Windows_NT,$(OS)),.exe,)

# Production install replaced by `make upgrade` (Windows only).
# Override on the command line, e.g.
#   make upgrade UPGRADE_EXE=D:/Other/FirenebRouter.exe
UPGRADE_EXE    ?= D:/App/Tools/FirenebRouter/FirenebRouter.exe
UPGRADE_CONFIG ?= D:/App/Tools/FirenebRouter/config.json
UPGRADE_FROM   ?= $(DIST_DIR)/$(BINARY)$(EXT)

# On Windows, make falls back to cmd.exe when sh.exe is not on PATH.
# That breaks every recipe below (rm / cp / if [ ]) and the errors look like
# encoding problems, so resolve a real sh before anything else.
ifeq ($(OS),Windows_NT)
  sp        := $(subst ,, )
  PATH_SEP  := $(if $(findstring ;,$(PATH)),;,:)
  _pathdirs := $(if $(filter ;,$(PATH_SEP)),$(subst ;, ,$(subst \,/,$(PATH))),$(subst :, ,$(PATH)))
  # 1) sh.exe already on PATH
  SH_EXE    := $(firstword $(wildcard $(addsuffix /sh.exe,$(_pathdirs))))
  # 2) only Git's cmd dir on PATH: use its sibling usr/bin
  _gitroots := $(patsubst %/cmd,%,$(filter %/cmd,$(_pathdirs)))
  ifeq ($(SH_EXE),)
    SH_EXE := $(firstword $(foreach d,$(_gitroots),\
                $(if $(wildcard $(d)/usr/bin/sh.exe),$(d)/usr/bin/sh.exe)))
  endif
  # 3) default Git for Windows install locations
  ifeq ($(SH_EXE),)
    SH_EXE := $(firstword $(foreach d,C:/Program$(sp)Files/Git C:/Program$(sp)Files$(sp)(x86)/Git,\
                $(if $(wildcard $(d)/usr/bin/sh.exe),$(d)/usr/bin/sh.exe)))
  endif
  ifneq ($(SH_EXE),)
    SHELL      := $(SH_EXE)
    export PATH := $(dir $(SH_EXE))$(PATH_SEP)$(PATH)
  endif
endif

# Track whether VERSION came from the caller before the default assignment.
# `make upgrade` bumps VERSION automatically unless it was set explicitly.
VERSION_FROM_CALLER := $(filter command line environment override,$(origin VERSION))

VERSION ?= $(shell cat VERSION 2>/dev/null || git describe --tags --abbrev=0 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD)
RELEASE_DATE ?= $(shell date +%Y-%m-%d)

# Dev mode (wails dev) adds the "dev" build tag automatically. It uses its own
# port so it can run beside the installed build (which keeps 4169), reads the
# repo-root config.json, and disables the single-instance lock.
DEV_LISTEN ?= 127.0.0.1:4179

.PHONY: help run build dist web clean sync-frontend upgrade

help:
	@echo "Fireneb Router - available commands"
	@echo ""
	@echo "  make run             wails dev (dev build: config.json, listen $(DEV_LISTEN), multi-instance ok)"
	@echo "  make build           build $(DIST_DIR)/$(BINARY)$(EXT) (Wails desktop) with config, CONFIGURATION.md and NOTICE.txt"
	@echo "  make sync-frontend   copy internal/web/assets -> frontend/dist"
	@echo "  make dist            cross-compile $(words $(PLATFORMS)) platforms into $(DIST_DIR)/"
	@echo "  make web             build Linux server binary (serve + embedded panel) into $(DIST_DIR)/web/"
	@echo "  make upgrade         bump VERSION patch, build, then stop/replace/restart the production exe (Windows)"
	@echo "  make clean           remove $(DIST_DIR)/ and build/bin/"
	@echo ""
	@echo "  upgrade targets: $(UPGRADE_EXE)"
	@echo "  variables: VERSION=$(VERSION) COMMIT=$(COMMIT) RELEASE_DATE=$(RELEASE_DATE) DEV_LISTEN=$(DEV_LISTEN)"

run:
	@command -v wails >/dev/null 2>&1 || { echo "[error] wails not found"; exit 1; }; \
	echo "[run] wails dev (dev listen $(DEV_LISTEN), multi-instance allowed)"; \
	FIRENEB_ROUTER_DEV_LISTEN="$(DEV_LISTEN)" wails dev

sync-frontend:
	@echo "[ok] frontend is built by Vite (wails build / npm run build)"

# Local single-platform build with version stamp and config.
# Prefers wails build; falls back to vite build + go build -H windowsgui.
build:
	@ver="$(VERSION)"; [ -n "$$ver" ] || ver=dev; \
	commit="$(COMMIT)"; \
	release="$(RELEASE_DATE)"; \
	ext=$$([ "$(OS)" = "Windows_NT" ] && echo .exe); \
	rm -rf $(DIST_DIR) && mkdir -p $(DIST_DIR) || exit 1; \
	if command -v wails >/dev/null 2>&1; then \
	  echo "[build] wails -> $(DIST_DIR)/$(BINARY)$$ext ($$ver, $$release)"; \
	  wails build -devtools -trimpath \
	    -ldflags "-X main.version=$$ver -X main.commit=$$commit -X main.releaseDate=$$release" \
	    -o $(BINARY)$$ext || exit 1; \
	  if [ -f build/bin/$(BINARY)$$ext ]; then cp build/bin/$(BINARY)$$ext $(DIST_DIR)/; \
	  elif [ -f build/bin/$(BINARY) ]; then cp build/bin/$(BINARY) $(DIST_DIR)/$(BINARY)$$ext; \
	  else echo "wails output missing"; exit 1; fi; \
	else \
	  echo "[build] vite frontend"; \
	  (cd frontend && npm install && npm run build) || exit 1; \
	  ldflags="-X main.version=$$ver -X main.commit=$$commit -X main.releaseDate=$$release"; \
	  [ "$(OS)" = "Windows_NT" ] && ldflags="$$ldflags -H windowsgui"; \
	  echo "[build] go -> $(DIST_DIR)/$(BINARY)$$ext ($$ver)"; \
	  go build -trimpath -tags devtools -ldflags "$$ldflags" -o $(DIST_DIR)/$(BINARY)$$ext $(PKG) || exit 1; \
	fi; \
	if [ -f config.json ]; then cp config.json $(DIST_DIR)/; \
	else echo "[skip] config.json not found: run $(DIST_DIR)/$(BINARY)$$ext gen-config"; fi; \
	if [ -f docs/CONFIGURATION.md ]; then cp docs/CONFIGURATION.md $(DIST_DIR)/; echo "[ok] CONFIGURATION.md -> $(DIST_DIR)/"; \
	else echo "[skip] docs/CONFIGURATION.md not found"; fi; \
	if [ -f NOTICE.txt ]; then cp NOTICE.txt $(DIST_DIR)/; echo "[ok] NOTICE.txt -> $(DIST_DIR)/"; \
	else echo "[skip] NOTICE.txt not found"; fi; \
	echo "[ok] $(DIST_DIR)/"

# Cross-compile matrix. Non-Windows targets are headless-capable go builds
# (Wails desktop shell is Windows-primary for tray UX).
dist:
	@echo "[build] vite frontend"
	@cd frontend && npm install && npm run build
	@rm -rf $(DIST_DIR) && mkdir -p $(DIST_DIR)
	@for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; ext=; \
	  ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.releaseDate=$(RELEASE_DATE)"; \
	  [ "$$os" = windows ] && ext=.exe && ldflags="$$ldflags -H windowsgui"; \
	  echo "[build] $(DIST_DIR)/$(BINARY)-$$os-$$arch$$ext"; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
	    -ldflags "$$ldflags" \
	    -o $(DIST_DIR)/$(BINARY)-$$os-$$arch$$ext $(PKG) || exit 1; \
	done
	@if [ -f docs/CONFIGURATION.md ]; then cp docs/CONFIGURATION.md $(DIST_DIR)/; echo "[ok] CONFIGURATION.md -> $(DIST_DIR)/"; \
	else echo "[skip] docs/CONFIGURATION.md not found"; fi
	@if [ -f NOTICE.txt ]; then cp NOTICE.txt $(DIST_DIR)/; echo "[ok] NOTICE.txt -> $(DIST_DIR)/"; \
	else echo "[skip] NOTICE.txt not found"; fi
	@echo "[ok] $(words $(PLATFORMS)) platforms -> $(DIST_DIR)/"

clean:
	@rm -rf $(DIST_DIR) build/bin
	@echo "[ok] removed $(DIST_DIR)/ and build/bin/"
# Web/server build: one Linux binary with the embedded Vue dashboard.
# `serve` runs the proxy + panel without Wails; see docs/WEB_DEPLOY.md.
web:
	@echo "[build] vite frontend"
	@cd frontend && npm install && npm run build
	@rm -rf $(DIST_DIR)/web && mkdir -p $(DIST_DIR)/web
	@echo "[build] $(DIST_DIR)/web/fireneb-router-linux-amd64"
	@CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
	  -ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.releaseDate=$(RELEASE_DATE)" \
	  -o $(DIST_DIR)/web/fireneb-router-linux-amd64 . || exit 1
	@cp deploy/fireneb-router.service $(DIST_DIR)/web/ 2>/dev/null || true
	@cp docs/WEB_DEPLOY.md docs/CONFIGURATION.md $(DIST_DIR)/web/ 2>/dev/null || true
	@cp NOTICE.txt $(DIST_DIR)/web/ 2>/dev/null || true
	@echo "[ok] $(DIST_DIR)/web/"

# Build a fresh exe, then upgrade the running production install in place:
# stop current instance -> backup to <exe>.bak -> replace -> start.
# Rolls back to the backup if the new exe fails to start.
# Windows only; the target config file is never modified.
upgrade:
	@if [ "$(OS)" != "Windows_NT" ]; then \
	  echo "[error] make upgrade is Windows-only"; exit 1; \
	fi; \
	if [ -z "$(VERSION_FROM_CALLER)" ]; then \
	  sh scripts/bump-version.sh || exit 1; \
	fi; \
	$(MAKE) --no-print-directory build || exit 1; \
	[ -f "$(UPGRADE_FROM)" ] || { \
	  echo "[error] build output missing: $(UPGRADE_FROM)"; exit 1; \
	}; \
	sh scripts/upgrade.sh --from "$(UPGRADE_FROM)" --to "$(UPGRADE_EXE)" --config "$(UPGRADE_CONFIG)"
