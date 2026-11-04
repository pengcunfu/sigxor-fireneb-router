# ccproxy common commands. Run bare `make` for help.
# Keep this file ASCII-only: GNU Make 4.4.1 on Windows misreads UTF-8 comments.
.DEFAULT_GOAL := help

BINARY    := fireneb-router
DIST_DIR  := dist
SCRIPTS   := scripts
PKG       := ./cmd/ccproxy
PLATFORMS := windows/amd64 linux/amd64 darwin/amd64 darwin/arm64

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

VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)

.PHONY: help build dist clean

help:
	@echo "Fireneb Router - available commands"
	@echo ""
	@echo "  make build     build $(DIST_DIR)/$(BINARY) with launchers and config.json"
	@echo "  make dist      cross-compile $(words $(PLATFORMS)) platforms into $(DIST_DIR)/"
	@echo "  make clean     remove $(DIST_DIR)/"
	@echo ""
	@echo "  variables: VERSION=$(VERSION) COMMIT=$(COMMIT)"

# Local single-platform build with version stamp, plus launchers and config.
# On Windows the binary is a GUI subsystem app (-H windowsgui): no console flash
# on double-click; CLI still works via AttachParentConsole.
build:
	@ver="$(VERSION)"; [ -n "$$ver" ] || ver=dev; \
	commit="$(COMMIT)"; \
	ext=$$([ "$(OS)" = "Windows_NT" ] && echo .exe); \
	ldflags="-X main.version=$$ver -X main.commit=$$commit"; \
	[ "$(OS)" = "Windows_NT" ] && ldflags="$$ldflags -H windowsgui"; \
	echo "[build] $(DIST_DIR)/$(BINARY)$$ext ($$ver)"; \
	rm -rf $(DIST_DIR) && mkdir -p $(DIST_DIR) || exit 1; \
	go build -trimpath -ldflags "$$ldflags" \
	  -o $(DIST_DIR)/$(BINARY)$$ext $(PKG) || exit 1; \
	cp $(SCRIPTS)/claude-fireneb-router.cmd $(SCRIPTS)/claude-fireneb-router.json $(SCRIPTS)/codex-fireneb-router.cmd $(DIST_DIR)/ || exit 1; \
	if [ -f config.json ]; then cp config.json $(DIST_DIR)/; \
	else echo "[skip] config.json not found: run $(DIST_DIR)/$(BINARY)$$ext gen-config"; fi; \
	echo "[ok] $(DIST_DIR)/"

# Cross-compile matrix, one binary per platform.
dist:
	@rm -rf $(DIST_DIR) && mkdir -p $(DIST_DIR)
	@for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; ext=; \
	  ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)"; \
	  [ "$$os" = windows ] && ext=.exe && ldflags="$$ldflags -H windowsgui"; \
	  echo "[build] $(DIST_DIR)/$(BINARY)-$$os-$$arch$$ext"; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
	    -ldflags "$$ldflags" \
	    -o $(DIST_DIR)/$(BINARY)-$$os-$$arch$$ext $(PKG) || exit 1; \
	done
	@echo "[ok] $(words $(PLATFORMS)) platforms -> $(DIST_DIR)/"

clean:
	@rm -rf $(DIST_DIR)
	@echo "[ok] removed $(DIST_DIR)/"
