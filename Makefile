.PHONY: test smoke smoke-win frontend-install frontend-build winres webview-host build-win package-win serve-update clean

APP_NAME := AzurSQL.exe
APP_VERSION := 1.7.0
OUT_DIR  := build/bin
PORTABLE_DIR := AzurSQL-win64-portable

test:
	go test -race -v ./internal/...

smoke:
	go run ./cmd/oracle-smoke -tns ./tnsnames.ora -creds-file ./dbtest.txt -timeout 15s

smoke-win:
	mkdir -p $(OUT_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o $(OUT_DIR)/oracle-smoke.exe ./cmd/oracle-smoke

frontend-install:
	cd frontend && pnpm install --allow-build=esbuild --allow-build=vue-demi

frontend-build:
	cd frontend && pnpm typecheck && pnpm build

winres:
	go run ./cmd/gen-winres
	go run github.com/tc-hib/go-winres@latest make --in build/windows/winres.json --out rsrc --arch amd64

webview-host:
	@if command -v x86_64-w64-mingw32-g++ >/dev/null 2>&1; then \
		mkdir -p plugins/mini-web && \
		x86_64-w64-mingw32-g++ -std=c++17 -O2 -Wall -Wextra -D_WIN64 -DWIN32_LEAN_AND_MEAN \
			-Itools/webview-host/third_party tools/webview-host/src/webview_host.cpp \
			-o plugins/mini-web/webview-host.exe \
			-municode -mwindows -static -static-libgcc -static-libstdc++ -s \
			-lole32 -luuid -lshell32 -lshlwapi -lgdi32 -luser32 -lkernel32 -ladvapi32; \
	else \
		echo "Skipping webview-host (x86_64-w64-mingw32-g++ not found)"; \
	fi

build-win: frontend-build
	mkdir -p $(OUT_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="-H windowsgui -s -w" -o $(OUT_DIR)/$(APP_NAME) .

package-win: winres webview-host build-win
	rm -rf $(PORTABLE_DIR)
	mkdir -p $(PORTABLE_DIR)
	cp $(OUT_DIR)/$(APP_NAME) $(PORTABLE_DIR)/$(APP_NAME)
	if [ -d plugins ]; then cp -r plugins $(PORTABLE_DIR)/plugins; fi
	printf '%s\n' \
		'AzurSQL Portable v$(APP_VERSION) (Windows x64)' \
		'=====================================' \
		'' \
		'Portable Oracle Database IDE built with Pure Go (CGO_ENABLED=0), go-ora/v2, modernc.org/sqlite, and Wails v2 (WebView2).' \
		'' \
		'How to Run:' \
		'1. Copy AzurSQL.exe into any writable folder (e.g. D:\App\AzurSQL\).' \
		'2. Double-click AzurSQL.exe (Windows 10/11 includes WebView2; no Admin rights or Oracle Instant Client required).' \
		'3. On first launch, AzurSQL automatically creates .\data\azursql.db beside AzurSQL.exe with Windows DPAPI encrypted credentials.' \
		'' \
		'Shortcuts:' \
		'- F8         Execute SQL / Compile PL/SQL / Run Test' \
		'- F5         Explain Plan' \
		'- Shift+Esc  Break running execution' \
		'- F10        Commit current tab transaction' \
		'- Shift+F10  Rollback current tab transaction' \
		'- Ctrl+E     Recall Query History (FTS5) & SQL Snippets' \
		'- Ctrl+B     Toggle Left Sidebar' \
		'- Ctrl+N     New SQL Window' \
		'- Ctrl+Tab   Switch open tabs' \
		> $(PORTABLE_DIR)/README.txt

serve-update:
	go run ./cmd/update-server -dir ./$(PORTABLE_DIR) -addr 0.0.0.0:17890

clean:
	rm -rf $(OUT_DIR) $(PORTABLE_DIR) frontend/dist rsrc_windows_*.syso
