# ============================================================
#  SigxorRouter - build / release entry point
#  Run `make` (or `make help`) for the target list.
#
#  KEEP THIS FILE PURE ASCII. GNU Make on Windows transcodes
#  non-ASCII text read from the makefile, so UTF-8 comments and
#  strings come out as mojibake in `make help`.
#  Check: LC_ALL=C grep -c '[^ -~	]' Makefile    # must be 0
# ============================================================

# --- Windows shell bootstrap (do not remove) -----------------------------
ifeq ($(OS),Windows_NT)
  sp       := $(subst ,, )
  GIT_ROOT := $(patsubst %/cmd,%,$(firstword $(filter %/cmd,$(subst ;, ,$(subst \,/,$(PATH))))))
  ifeq ($(wildcard $(GIT_ROOT)/usr/bin/sh.exe),)
    GIT_ROOT := $(firstword $(foreach d,C:/Program$(sp)Files/Git C:/Program$(sp)Files$(sp)(x86)/Git,\
                  $(if $(wildcard $(d)/usr/bin/sh.exe),$(d))))
  endif
  ifneq ($(GIT_ROOT),)
    PATH_SEP := $(if $(findstring ;,$(PATH)),;,:)
    SHELL    := $(GIT_ROOT)/usr/bin/sh.exe
    export PATH := $(GIT_ROOT)/usr/bin$(PATH_SEP)$(PATH)
  endif
endif

# ============================================================
#  CONFIG
# ============================================================
sp := $(subst ,, )
PS ?= $(if $(wildcard C:/Program$(sp)Files/PowerShell/7/pwsh.exe),pwsh,powershell)

BINARY    := SigxorRouter
DIST_DIR  := dist
RELEASE_DIR := publish/release
PLATFORMS := windows/amd64 linux/amd64 darwin/amd64 darwin/arm64
VER       := $(strip $(file <VERSION))
RELEASE_ARGS ?=
ARGS         ?=
INSTALLER_ARGS ?=

# Dev mode (wails dev) uses its own port so it can run beside the installed
# build (which keeps 4169), reads the repo-root config.json, and disables the
# single-instance lock.
DEV_LISTEN ?= 127.0.0.1:4179

# Only forward build metadata that the caller explicitly provided; otherwise the
# PowerShell scripts read VERSION / git / today's date themselves.
VERSION_FROM_CALLER := $(filter command line environment override,$(origin VERSION))

BUILD_ARGS :=
ifneq ($(VERSION_FROM_CALLER),)
  BUILD_ARGS += -Version "$(VERSION)"
endif
ifneq ($(filter command line environment override,$(origin COMMIT)),)
  BUILD_ARGS += -Commit "$(COMMIT)"
endif
ifneq ($(filter command line environment override,$(origin RELEASE_DATE)),)
  BUILD_ARGS += -ReleaseDate "$(RELEASE_DATE)"
endif

.PHONY: help run build publish package dist web clean sync-frontend \
        test verify release

help:
	@echo "SigxorRouter - available commands"
	@echo "  current version: $(VER)"
	@echo ""
	@echo "  make run             wails dev (dev build: config.json, listen $(DEV_LISTEN), multi-instance ok)"
	@echo "  make build           build $(DIST_DIR)/$(BINARY).exe (Wails desktop) with config, CONFIGURATION.md and NOTICE"
	@echo "  make publish         portable zip -> $(RELEASE_DIR)/$(BINARY)-<ver>-win-x64.zip"
	@echo "  make package         NSIS setup -> $(DIST_DIR)/installer/ (runs build, needs makensis)"
	@echo "  make sync-frontend   check frontend build note"
	@echo "  make dist            cross-compile $(words $(PLATFORMS)) platforms into $(DIST_DIR)/"
	@echo "  make web             build Linux server binary (serve + embedded panel) into $(DIST_DIR)/web/"
	@echo "  make test            run Go unit tests"
	@echo "  make verify          check VERSION / wails.json / CHANGELOG agree"
	@echo "  make release         verify, then tag vX.Y.Z and push"
	@echo "  make clean           remove $(DIST_DIR)/, build/bin/ and $(RELEASE_DIR)/"
	@echo ""
	@echo "  scripts: scripts/*.ps1"

run:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/run.ps1 -Listen "$(DEV_LISTEN)"

sync-frontend:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/sync-frontend.ps1

build:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/build.ps1 $(BUILD_ARGS)

publish: build
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/publish.ps1 $(ARGS)

package: build
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/build-installer.ps1 $(INSTALLER_ARGS)
	@echo "[ok] installer -> $(DIST_DIR)/installer"

dist:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/dist.ps1 $(BUILD_ARGS)

web:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/web.ps1 $(BUILD_ARGS)

clean:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/clean.ps1

test:
	@go test ./...

verify:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/verify-version.ps1 $(ARGS)

release:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/release.ps1 $(RELEASE_ARGS)
