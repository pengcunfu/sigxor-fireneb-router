# Fireneb Router common commands. Run bare `make` for help.
# Keep this file ASCII-only: GNU Make 4.4.1 on Windows misreads UTF-8 comments.
# All recipes delegate to PowerShell scripts under scripts/ (no sh.exe needed).
.DEFAULT_GOAL := help

ifeq ($(OS),Windows_NT)
  SHELL := cmd.exe
endif

PS := powershell -NoProfile -ExecutionPolicy Bypass -File

BINARY    := FirenebRouter
DIST_DIR  := dist
PLATFORMS := windows/amd64 linux/amd64 darwin/amd64 darwin/arm64

# Production install replaced by `make upgrade` (Windows only).
# Override on the command line, e.g.
#   make upgrade UPGRADE_EXE=D:/Other/FirenebRouter.exe
UPGRADE_EXE    ?= D:/App/Tools/FirenebRouter/FirenebRouter.exe
UPGRADE_CONFIG ?= D:/App/Tools/FirenebRouter/config.json
UPGRADE_FROM   ?= $(DIST_DIR)/$(BINARY).exe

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

UPGRADE_ARGS := -From "$(UPGRADE_FROM)" -To "$(UPGRADE_EXE)" -Config "$(UPGRADE_CONFIG)"
ifneq ($(VERSION_FROM_CALLER),)
  UPGRADE_ARGS += -Version "$(VERSION)"
else
  UPGRADE_ARGS += -Bump
endif
ifneq ($(filter command line environment override,$(origin COMMIT)),)
  UPGRADE_ARGS += -Commit "$(COMMIT)"
endif
ifneq ($(filter command line environment override,$(origin RELEASE_DATE)),)
  UPGRADE_ARGS += -ReleaseDate "$(RELEASE_DATE)"
endif

.PHONY: help run build dist web clean sync-frontend upgrade

help:
	@echo Fireneb Router - available commands
	@echo.
	@echo   make run             wails dev (dev build: config.json, listen $(DEV_LISTEN), multi-instance ok)
	@echo   make build           build $(DIST_DIR)/$(BINARY).exe (Wails desktop) with config, CONFIGURATION.md and NOTICE.txt
	@echo   make sync-frontend   check frontend build note
	@echo   make dist            cross-compile $(words $(PLATFORMS)) platforms into $(DIST_DIR)/
	@echo   make web             build Linux server binary (serve + embedded panel) into $(DIST_DIR)/web/
	@echo   make upgrade         bump VERSION patch, build, then stop/replace/restart the production exe (Windows)
	@echo   make clean           remove $(DIST_DIR)/ and build/bin/
	@echo.
	@echo   upgrade targets: $(UPGRADE_EXE)
	@echo   scripts: scripts/*.ps1

run:
	@$(PS) scripts/run.ps1 -Listen "$(DEV_LISTEN)"

sync-frontend:
	@$(PS) scripts/sync-frontend.ps1

build:
	@$(PS) scripts/build.ps1 $(BUILD_ARGS)

dist:
	@$(PS) scripts/dist.ps1 $(BUILD_ARGS)

web:
	@$(PS) scripts/web.ps1 $(BUILD_ARGS)

clean:
	@$(PS) scripts/clean.ps1

# Build a fresh exe, then upgrade the running production install in place:
# stop current instance -> backup to <exe>.bak -> replace -> start.
# Rolls back to the backup if the new exe fails to start.
# Windows only; the target config file is never modified.
upgrade:
	@$(PS) scripts/upgrade-all.ps1 $(UPGRADE_ARGS)
