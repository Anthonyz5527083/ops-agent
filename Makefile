BIN := bin

.PHONY: all build demo test race eval evidence replay replay-client-go compare serve web vet fmt tidy clean

all: build

## build: 编译 ops-agent 到 bin/
build:
	go build -o $(BIN)/ops-agent ./cmd/ops-agent

## demo: 离线跑三个典型 case（不需要集群 / API key）
demo: build
	@echo '=== crashloop ==='
	./$(BIN)/ops-agent run -planner rules -case crashloop
	@echo
	@echo '=== imagepull ==='
	./$(BIN)/ops-agent run -planner rules -case imagepull
	@echo
	@echo '=== oom ==='
	./$(BIN)/ops-agent run -planner rules -case oom

## test: 单测（fixture，无网络）
test:
	go test -count=1 ./...

race:
	go test -race -count=1 ./...

## eval: 跑 testdata/eval/cases.json
eval: build
	./$(BIN)/ops-agent eval

## web: 安装依赖并构建前端到 web/dist
web:
	cd web && npm ci && npm run build

## serve: 启动 HTTP 接口和网页界面 http://127.0.0.1:8080
serve: build
	./$(BIN)/ops-agent serve

evidence: build
	./$(BIN)/ops-agent eval -planner rules

replay: build
	./$(BIN)/ops-agent eval -planner rules -fixtures testdata/k3s -cases testdata/eval/k3s.json -data data/k3s-rules

replay-client-go: build
	./$(BIN)/ops-agent eval -planner rules -fixtures testdata/clientgo -cases testdata/eval/clientgo.json -data data/clientgo-rules

## compare: 校验冻结留出集并跑离线规则
compare: build
	./$(BIN)/ops-agent compare

vet:
	go vet ./...

fmt:
	gofmt -l -w .

tidy:
	go mod tidy

clean:
	rm -rf $(BIN) data/*.json data/eval
