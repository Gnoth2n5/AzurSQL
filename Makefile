.PHONY: test smoke smoke-win frontend-install frontend-build build-win clean

APP_NAME := AzurSQL.exe
OUT_DIR  := build/bin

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

build-win: frontend-build
	mkdir -p $(OUT_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="-H windowsgui -s -w" -o $(OUT_DIR)/$(APP_NAME) .

clean:
	rm -rf $(OUT_DIR) frontend/dist
