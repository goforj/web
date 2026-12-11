
HELP_FUN = %help; while (<>) { /^([A-Za-z0-9_-]+)\s*:.*\#\#(?:@([A-Za-z0-9_-]+))?\s(.*)$$/ or next; push @{$$help{$$2 || "other"}}, [$$1, $$3]; $$width = length($$1) if length($$1) > $$width } print "\e[1;97m$(or $(HELP_NAME),$(notdir $(CURDIR)))\e[0m\n\n"; for $$category (sort keys %help) { print "\e[1;97m$$category\e[0m\n"; for $$entry (@{$$help{$$category}}) { printf "  \e[1;32m%-*s\e[0m  \e[90m%s\e[0m\n", $$width, $$entry->[0], $$entry->[1] } }

help: ##@other Show this help.
	@perl -e '$(HELP_FUN)' $(MAKEFILE_LIST)

##@benchmarks
bench: ##@benchmarks Benchmark the Echo adapter.
	go test ./adapter/echoweb -run '^$$' -bench 'Benchmark(Echo|Web)(PlainText|ParamsJSON|MiddlewareChain|MiddlewareChainSingleUse|GroupAndRouteMiddleware|Compress|BodyDump|WebSocketJSON|WebSocketJSONPersistent)$$' -benchmem

WEBINDEX_P95 ?= 50ms
.PHONY: bench-index
bench-index: ##@benchmarks Check 5,000-route cached builds against the full index and a 50 ms p95 budget.
	GOWORK=off WEBINDEX_P95="$(WEBINDEX_P95)" go test ./webindex -run '^$$' -bench '^BenchmarkCachedBuild5000Routes$$' -benchtime=40x -benchmem -count=1

bench-frameworks: ##@benchmarks Benchmark supported HTTP frameworks.
	cd docs && GOWORK=off go test ./bench -run '^$$' -bench '^BenchmarkHTTPStacks$$' -benchmem -count=1 -cpu=1

bench-svg: ##@benchmarks Render and verify benchmark SVG snapshots.
	cd docs && BENCH_RENDER=1 BENCH_REQUIRE_CLEAN_SNAPSHOT=1 GOWORK=off go test -timeout 30m -tags=benchrender ./bench -run '^TestRenderBenchmarks$$' -count=1 -v

bench-svg-preview: ##@benchmarks Render benchmark SVG previews without a clean snapshot.
	cd docs && BENCH_RENDER=1 BENCH_ALLOW_DIRTY=1 GOWORK=off go test -tags=benchrender ./bench -run '^TestRenderBenchmarks$$' -count=1 -v

bench-svg-render: ##@benchmarks Render benchmark SVGs without verification.
	cd docs && BENCH_RENDER=1 BENCH_RENDER_ONLY=1 GOWORK=off go test -tags=benchrender ./bench -run '^TestRenderBenchmarks$$' -count=1 -v

bench-svg-verify: ##@benchmarks Verify benchmark SVG snapshots.
	cd docs && BENCH_RENDER=1 BENCH_RENDER_ONLY=1 BENCH_REQUIRE_CLEAN_SNAPSHOT=1 GOWORK=off go test -tags=benchrender ./bench -run '^TestRenderBenchmarks$$' -count=1 -v

##@tests
test: ##@tests Run the test suites.
	go test ./...
	go -C docs test ./...
	go -C examples test ./...

##@analysis
vet: ##@analysis Run Go vet for every module.
	go vet ./...
	go -C docs vet ./...
	go -C examples vet ./...

##@documentation
generate: ##@documentation Regenerate documentation examples and README content.
	go -C docs run ./examplegen/main.go
	go -C docs run ./readme/main.go

docs-watch: ##@documentation Watch source changes and regenerate documentation.
	sh docs/watcher.sh
