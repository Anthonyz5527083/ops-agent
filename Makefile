BIN := bin

.PHONY: all build demo test eval evidence vet fmt tidy clean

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

## eval: 跑 testdata/eval/cases.json
eval: build
	./$(BIN)/ops-agent eval

evidence: build
	./$(BIN)/ops-agent eval -planner rules

vet:
	go vet ./...

fmt:
	gofmt -l -w .

tidy:
	go mod tidy

clean:
	rm -rf $(BIN) data/*.json data/eval
