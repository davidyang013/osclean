BIN := osclean
PREFIX ?= /usr/local
APP := desktop/build/Osclean.app

.PHONY: build test install uninstall fmt vet clean app run-app dmg desktop install-desktop

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BIN) .

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

install: build
	install -d $(PREFIX)/bin
	install -m 0755 $(BIN) $(PREFIX)/bin/$(BIN)

uninstall:
	rm -f $(PREFIX)/bin/$(BIN)

clean:
	rm -f $(BIN)

# ─────────────── macOS 桌面版 ───────────────

app:
	./desktop/build.sh

run-app: app
	open "$(APP)"

dmg: app
	./desktop/make-dmg.sh

desktop: app

install-desktop: app
	ditto "$(APP)" /Applications/Osclean.app
	@echo "已安装到 /Applications/Osclean.app"
