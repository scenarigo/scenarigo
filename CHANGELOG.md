# CHANGELOG

## [v0.29.2](https://github.com/scenarigo/scenarigo/compare/v0.29.1...v0.29.2) - 2026-12-09

### Testing
- test(reporter): check the parallel limit on random trees by @zoncoen in https://github.com/scenarigo/scenarigo/pull/900
- test(reporter): add a TLA+ model of the parallel-slot protocol by @zoncoen in https://github.com/scenarigo/scenarigo/pull/901
- test(reporter): check the runs of the reporter against the TLA+ model by @zoncoen in https://github.com/scenarigo/scenarigo/pull/902
- fix(examples): align plugin modules with the checkout before the build by @zoncoen in https://github.com/scenarigo/scenarigo/pull/907

## [v0.29.1](https://github.com/scenarigo/scenarigo/compare/v0.29.0...v0.29.1) - 2026-12-08

### Bug Fixes
- fix: make --parallel limit the number of scenarios that run at once by @youxkei in https://github.com/scenarigo/scenarigo/pull/897
- fix(reporter): do not count the wait for a parallel slot against maxElapsedTime by @zoncoen in https://github.com/scenarigo/scenarigo/pull/898
- fix(reporter): run teardowns and cleanups inside the parallel slot by @zoncoen in https://github.com/scenarigo/scenarigo/pull/899
### Dependency Upgrades
- chore(deps): bump golang.org/x/tools to read Go tip's export data v6 by @zoncoen in https://github.com/scenarigo/scenarigo/pull/891

## [v0.29.0](https://github.com/scenarigo/scenarigo/compare/v0.28.1...v0.29.0) - 2026-11-04

### New Features
- feat(context): expose the root directory of the run via Context.RootDir by @zoncoen in https://github.com/scenarigo/scenarigo/pull/872
### Dependency Upgrades
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/847
- chore(deps): bump golang.org/x/tools to read Go tip's export data by @zoncoen in https://github.com/scenarigo/scenarigo/pull/874
- chore(deps): bump go.opentelemetry.io/proto/otlp from 1.11.0 to 1.11.1 in the go-patch group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/870
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/871
- chore(deps): bump google.golang.org/grpc from 1.84.0 to 1.85.0 in /plugin/testdata/wasm/src in the go-minor group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/873

## [v0.28.1](https://github.com/scenarigo/scenarigo/compare/v0.28.0...v0.28.1) - 2026-10-27

### New Features
- cmd: let OTEL_TRACES_EXPORTER select the traces exporter by @zoncoen in https://github.com/scenarigo/scenarigo/pull/866

## [v0.28.0](https://github.com/scenarigo/scenarigo/compare/v0.27.0...v0.28.0) - 2026-10-27

### New Features
- Add OpenTelemetry tracing and W3C trace context propagation by @zoncoen in https://github.com/scenarigo/scenarigo/pull/857
### Dependency Upgrades
- chore(deps): bump golang.org/x/tools from 0.50.0 to 0.51.0 in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/850
- chore(deps): bump the github-actions group across 1 directory with 5 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/856
- chore(deps): bump the go-minor group across 1 directory with 13 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/864
- chore(deps): bump Songmu/tagpr from 1.21.2 to 1.21.4 in the github-actions group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/865
### Testing
- test(plugin): copy the test git repositories instead of renaming them by @zoncoen in https://github.com/scenarigo/scenarigo/pull/858
- test(reporter): pin the durations TestReporter_Print* compare by @zoncoen in https://github.com/scenarigo/scenarigo/pull/859

## [v0.27.0](https://github.com/scenarigo/scenarigo/compare/v0.26.2...v0.27.0) - 2026-09-29

### New Features
- feat(grpc): support custom client with reflection API by @goccy in https://github.com/scenarigo/scenarigo/pull/703
- feat(grpc): add gRPC streaming support by @zoncoen in https://github.com/scenarigo/scenarigo/pull/733
- feat!: migrate to query-go v2 by @zoncoen in https://github.com/scenarigo/scenarigo/pull/822
- feat(plugin): migrate plugin sources to the query-go v2 API by @zoncoen in https://github.com/scenarigo/scenarigo/pull/830
- feat(plugin): build WASM plugins with GOTOOLCHAIN=auto by @zoncoen in https://github.com/scenarigo/scenarigo/pull/832
- feat(template): support non-literal index expressions by @zoncoen in https://github.com/scenarigo/scenarigo/pull/817
- feat(plugin): add opt-in idle polling for WASM plugins by @zoncoen in https://github.com/scenarigo/scenarigo/pull/845
### Bug Fixes
- fix(plugin): report an unresolved import in the extractor migration by @zoncoen in https://github.com/scenarigo/scenarigo/pull/842
- fix(template): stop writing a shared struct back into itself by @utahta in https://github.com/scenarigo/scenarigo/pull/833
### Code Refactoring
- perf(plugin): cache service descriptors resolved via gRPC reflection in WASM guest by @zoncoen in https://github.com/scenarigo/scenarigo/pull/784
- chore: require Go 1.26 by @zoncoen in https://github.com/scenarigo/scenarigo/pull/840
### Dependency Upgrades
- chore(deps): bump github.com/zoncoen/query-go from 1.3.2 to 1.4.0 in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/787
- chore(deps): bump the github-actions group across 1 directory with 4 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/790
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/785
- chore(deps): bump the github-actions group across 1 directory with 3 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/793
- chore(deps): bump google.golang.org/grpc from 1.81.1 to 1.82.0 in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/794
- chore(deps): bump google.golang.org/grpc from 1.81.1 to 1.82.0 in /plugin/testdata/wasm/src in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/795
- chore(deps): bump google.golang.org/grpc from 1.81.1 to 1.82.1 in /examples/wasm/plugin/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/804
- chore(deps): bump google.golang.org/grpc from 1.82.0 to 1.82.1 in /examples/default-value-with-nullish-coalescing-operator/plugin/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/805
- chore(deps): bump google.golang.org/grpc from 1.82.0 to 1.82.1 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/806
- chore(deps): bump the go-minor group across 1 directory with 4 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/807
- chore(deps): bump the github-actions group across 1 directory with 4 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/809
- chore(deps): bump google.golang.org/grpc from 1.82.0 to 1.83.0 in /plugin/testdata/wasm/src in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/808
- chore(deps): bump google.golang.org/protobuf from 1.36.11 to 1.36.12 in the go-patch group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/814
- chore(deps): bump google.golang.org/protobuf from 1.36.11 to 1.36.12 in /plugin/testdata/wasm/src in the go-patch group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/815
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/798
- chore(deps): bump google.golang.org/grpc from 1.82.1 to 1.83.1 in /examples/wasm/plugin/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/825
- chore(deps): bump google.golang.org/grpc from 1.83.0 to 1.83.1 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/826
- chore(deps): bump google.golang.org/grpc from 1.83.0 to 1.84.0 in /plugin/testdata/wasm/src in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/837
- chore(deps): bump the github-actions group across 1 directory with 3 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/834
- chore(deps): bump github.com/jhump/protoreflect from 1.18.0 to 1.18.1 in the go-patch group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/836
- chore(deps): bump golang.org/x/tools to v0.50.0 by @zoncoen in https://github.com/scenarigo/scenarigo/pull/841
- chore(deps): bump google.golang.org/grpc from 1.83.1 to 1.84.0 in the go-minor group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/846
- chore(deps): bump google.golang.org/grpc from 1.83.1 to 1.83.2 in /examples/wasm/plugin/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/838
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/839
### Testing
- test(reporter): make TestRun_NilPanic Go-version independent by @zoncoen in https://github.com/scenarigo/scenarigo/pull/791
- test(reporter): allow a late goroutine in TestDurationMeasurer by @zoncoen in https://github.com/scenarigo/scenarigo/pull/843

## [v0.26.2](https://github.com/scenarigo/scenarigo/compare/v0.26.1...v0.26.2) - 2026-06-11

### Bug Fixes
- fix(errors): fix MultiPathError.wrapf panic; ignore nil in Errors by @gasugesu in https://github.com/scenarigo/scenarigo/pull/779
- fix(plugin): normalize path before using it as the cache key by @gasugesu in https://github.com/scenarigo/scenarigo/pull/780
### Dependency Upgrades
- chore(deps): bump golang.org/x/mod from 0.34.0 to 0.36.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/762
- chore(deps): bump golang.org/x/text from 0.35.0 to 0.37.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/763
- chore(deps): bump google.golang.org/grpc from 1.80.0 to 1.81.1 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/767
- chore(deps): bump the github-actions group across 1 directory with 6 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/771
- chore(deps): bump google.golang.org/grpc from 1.79.3 to 1.81.1 in /plugin/testdata/wasm/src in the go-minor group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/772
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/774
- chore(deps): bump github.com/tetratelabs/wazero from 1.11.0 to 1.12.0 in the go-minor group across 1 directory by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/776
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/775
- chore(deps): bump the github-actions group across 1 directory with 3 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/781
- chore(deps): bump the go-minor group across 1 directory with 3 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/782
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/777

## [v0.26.1](https://github.com/scenarigo/scenarigo/compare/v0.26.0...v0.26.1) - 2026-05-11
### Bug Fixes
- fix(assert): prevent panic when actual value is nil by @utahta in https://github.com/scenarigo/scenarigo/pull/768
### Dependency Upgrades
- chore(deps): bump google.golang.org/grpc from 1.79.3 to 1.80.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/758
### Other Changes
- Release for v0.26.1 by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/760

## [v0.26.1](https://github.com/scenarigo/scenarigo/compare/v0.26.0...v0.26.1) - 2026-05-11
### Bug Fixes
- fix(assert): prevent panic when actual value is nil by @utahta in https://github.com/scenarigo/scenarigo/pull/768
### Dependency Upgrades
- chore(deps): bump google.golang.org/grpc from 1.79.3 to 1.80.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/758

## [v0.26.0](https://github.com/scenarigo/scenarigo/compare/v0.25.3...v0.26.0) - 2026-04-02
### New Features
- Add WithoutStdoutCapture option to allow concurrent Run calls by @vvakame in https://github.com/scenarigo/scenarigo/pull/706
### Dependency Upgrades
- chore(deps): bump golang.org/x/sync from 0.19.0 to 0.20.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/737
- chore(deps): bump google.golang.org/grpc from 1.79.1 to 1.79.2 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/739
- chore(deps): bump the github-actions group across 1 directory with 6 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/755
- chore(deps): bump golang.org/x/mod from 0.33.0 to 0.34.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/740
- chore(deps): bump golang.org/x/text from 0.34.0 to 0.35.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/741
- chore(deps): bump google.golang.org/grpc from 1.79.1 to 1.79.3 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/746
- chore(deps): bump github.com/fatih/color from 1.18.0 to 1.19.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/753
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/734

## [v0.25.3](https://github.com/scenarigo/scenarigo/compare/v0.25.2...v0.25.3) - 2026-03-17
### Bug Fixes
- fix(plugin): skip overrides with empty module path in updateRequireDirectives by @utahta in https://github.com/scenarigo/scenarigo/pull/743

## [v0.25.2](https://github.com/scenarigo/scenarigo/compare/v0.25.1...v0.25.2) - 2026-03-01
### Bug Fixes
- fix(plugin): fix FD leak, deadlock, and double-close in WasmPlugin by @zoncoen in https://github.com/scenarigo/scenarigo/pull/726
### Code Refactoring
- refactor(context): break circular imports between context, assert, and template packages by @zoncoen in https://github.com/scenarigo/scenarigo/pull/723
### Dependency Upgrades
- chore(deps): bump google.golang.org/grpc from 1.78.0 to 1.79.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/715
- chore(deps): bump google.golang.org/grpc from 1.78.0 to 1.79.0 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/716
- chore(deps): bump the github-actions group across 1 directory with 5 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/730
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/717
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/732

## [v0.25.1](https://github.com/scenarigo/scenarigo/compare/v0.25.0...v0.25.1) - 2026-02-18
### Bug Fixes
- fix(schema): preserve scenario filepath and metadata across Reset by @zoncoen in https://github.com/scenarigo/scenarigo/pull/714
- fix: ensure `RequestContext` is valid during teardown and propagate signal context by @zoncoen in https://github.com/scenarigo/scenarigo/pull/721
### Dependency Upgrades
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/708
- chore(deps): bump github.com/jhump/protoreflect from 1.17.0 to 1.18.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/699
- chore(deps): bump the github-actions group across 1 directory with 4 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/705
- chore(deps): bump golang.org/x/mod from 0.32.0 to 0.33.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/709

## [v0.25.0](https://github.com/scenarigo/scenarigo/compare/v0.24.1...v0.25.0) - 2026-02-11
### New Features
- Add scenarigo- prefix request headers/metadata for debugging by @zoncoen in https://github.com/scenarigo/scenarigo/pull/704
### Bug Fixes
- fix(template): prevent nil arguments from being replaced by *Context by @zoncoen in https://github.com/scenarigo/scenarigo/pull/707
- Fix cleanup process for wasm plugin by @goccy in https://github.com/scenarigo/scenarigo/pull/702
### Dependency Upgrades
- chore(deps): bump golang.org/x/text from 0.31.0 to 0.32.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/675
- chore(deps): bump the github-actions group across 1 directory with 8 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/683
- chore(deps): bump the github-actions group across 1 directory with 3 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/696
- update deps by @zoncoen in https://github.com/scenarigo/scenarigo/pull/697
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/698

## [v0.24.1](https://github.com/scenarigo/scenarigo/compare/v0.24.0...v0.24.1) - 2025-12-08
### Bug Fixes
- fix(cmd): fix list command not displaying output by @utahta in https://github.com/scenarigo/scenarigo/pull/674
### Dependency Upgrades
- chore(deps): bump github.com/goccy/go-yaml from 1.18.0 to 1.19.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/666
- chore(deps): bump golang.org/x/mod from 0.29.0 to 0.30.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/667
- chore(deps): bump google.golang.org/grpc from 1.76.0 to 1.77.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/668
- chore(deps): bump google.golang.org/grpc from 1.76.0 to 1.77.0 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/669
- chore(deps): bump github.com/spf13/cobra from 1.10.1 to 1.10.2 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/673
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/671

## [v0.24.0](https://github.com/scenarigo/scenarigo/compare/v0.23.0...v0.24.0) - 2025-11-30
### New Features
- Fix wasm plugin system by @goccy in https://github.com/scenarigo/scenarigo/pull/621
- Add CLI flags to override report output paths by @utahta in https://github.com/scenarigo/scenarigo/pull/652
- Buffer plugin stdout for parallel runs, add `Reporter.Print`, and auto-inject scenarigo context by @zoncoen in https://github.com/scenarigo/scenarigo/pull/653
- reset scenarios and steps on retries to re-evaluate templates by @zoncoen in https://github.com/scenarigo/scenarigo/pull/664
- add assert.any by @zoncoen in https://github.com/scenarigo/scenarigo/pull/665
### Bug Fixes
- copy global vars/secrets to avoid race conditions by @zoncoen in https://github.com/scenarigo/scenarigo/pull/645
- Fix wasm plugin system by @goccy in https://github.com/scenarigo/scenarigo/pull/646
### Dependency Upgrades
- chore(deps): bump Songmu/tagpr from 1.8.4 to 1.9.0 in the github-actions group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/614
- chore(deps): bump the go-minor group across 2 directories with 2 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/615
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/616
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/619
- chore(deps): bump google.golang.org/grpc from 1.75.0 to 1.75.1 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/624
- chore(deps): bump google.golang.org/grpc from 1.75.0 to 1.75.1 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/625
- chore(deps): bump actions/cache from 4.2.4 to 4.3.0 in the github-actions group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/627
- chore(deps): bump google.golang.org/protobuf from 1.36.8 to 1.36.9 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/623
- chore(deps): bump google.golang.org/protobuf from 1.36.8 to 1.36.9 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/626
- chore(deps): bump google.golang.org/protobuf from 1.36.9 to 1.36.10 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/628
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/630
- chore(deps): bump google.golang.org/grpc from 1.75.1 to 1.76.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/631
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/635
- chore(deps): bump golang.org/x/mod from 0.28.0 to 0.29.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/633
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/637
- chore(deps): bump the github-actions group with 2 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/641
- chore(deps): bump github.com/goccy/wasi-go from 0.3.0 to 0.3.1 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/640
- chore(deps): bump github.com/goccy/wasi-go from 0.3.1 to 0.3.2 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/642
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/643
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/644
- chore(deps): bump golang.org/x/sync from 0.17.0 to 0.18.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/648
- chore(deps): bump golang.org/x/crypto from 0.43.0 to 0.45.0 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/662
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/647

## [v0.23.0](https://github.com/scenarigo/scenarigo/compare/v0.22.1...v0.23.0) - 2025-09-08
### New Features
- Support WebAssembly Plugin System ( PoC ) by @goccy in https://github.com/scenarigo/scenarigo/pull/574
- Fix colorize feature by @goccy in https://github.com/scenarigo/scenarigo/pull/594
- Improve wasm plugin system by @goccy in https://github.com/scenarigo/scenarigo/pull/591
- implement scenario-level retry by @zoncoen in https://github.com/scenarigo/scenarigo/pull/613
### Dependency Upgrades
- bump dependencies by @zoncoen in https://github.com/scenarigo/scenarigo/pull/588
- chore(deps): bump google.golang.org/grpc from 1.73.0 to 1.74.2 by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/589
- chore(deps): bump google.golang.org/grpc from 1.73.0 to 1.74.2 in /plugin/testdata/wasm/src by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/590
- chore(deps): bump the github-actions group with 2 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/604
- chore(deps): bump the go-patch group across 2 directories with 1 update by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/603
- chore(deps): bump the go-minor group across 2 directories with 2 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/602
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/596
- chore(deps): bump actions/checkout from 4 to 5 in the github-actions group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/605
- chore(deps): bump the go-minor group across 2 directories with 1 update by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/606
- chore(deps): bump the go-patch group across 2 directories with 1 update by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/607
- chore(deps): bump the go-minor group across 1 directory with 2 updates by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/611
- chore(deps): bump actions/setup-go from 5 to 6 in the github-actions group by @dependabot[bot] in https://github.com/scenarigo/scenarigo/pull/610
- chore(deps): bump indirect modules by @scenarigo-bot[bot] in https://github.com/scenarigo/scenarigo/pull/608

## [v0.22.1](https://github.com/scenarigo/scenarigo/compare/v0.22.0...v0.22.1) - 2025-07-07
### Bug Fixes
- fix parallel flag by @zoncoen in https://github.com/scenarigo/scenarigo/pull/577

## [v0.22.0](https://github.com/scenarigo/scenarigo/compare/v0.21.3...v0.22.0) - 2025-07-05
### New Features
- add --parallel option by @zoncoen in https://github.com/scenarigo/scenarigo/pull/573
### Bug Fixes
- batch output to prevent write conflicts by @zoncoen in https://github.com/scenarigo/scenarigo/pull/576
### Dependency Upgrades
- chore(deps): bump golang.org/x/sync from 0.14.0 to 0.15.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/566
- chore(deps): bump github.com/sergi/go-diff from 1.3.1 to 1.4.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/567
- chore(deps): bump golang.org/x/mod from 0.24.0 to 0.25.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/569
- chore(deps): bump golang.org/x/text from 0.25.0 to 0.26.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/570
- chore(deps): bump indirect modules by @scenarigo-bot in https://github.com/scenarigo/scenarigo/pull/571
- chore(deps): bump google.golang.org/grpc from 1.72.2 to 1.73.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/568

## [v0.21.3](https://github.com/scenarigo/scenarigo/compare/v0.21.2...v0.21.3) - 2025-06-02
### Dependency Upgrades
- chore(deps): bump golang.org/x/net from 0.36.0 to 0.38.0 in /examples/grpc/plugin/src by @dependabot in https://github.com/scenarigo/scenarigo/pull/556
- chore(deps): bump google.golang.org/grpc from 1.71.1 to 1.72.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/557
- chore(deps): bump golang.org/x/sync from 0.13.0 to 0.14.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/559
- chore(deps): bump golang.org/x/text from 0.24.0 to 0.25.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/560
- chore(deps): bump dario.cat/mergo from 1.0.1 to 1.0.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/561
- chore(deps): bump indirect modules by @scenarigo-bot in https://github.com/scenarigo/scenarigo/pull/558
- chore(deps): bump google.golang.org/grpc from 1.72.0 to 1.72.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/562
- chore(deps): bump github.com/goccy/go-yaml from 1.17.1 to 1.18.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/564
- chore(deps): bump google.golang.org/grpc from 1.72.1 to 1.72.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/563

## [v0.21.2](https://github.com/scenarigo/scenarigo/compare/v0.21.1...v0.21.2) - 2025-04-12
### Bug Fixes
- fix auto migration from zoncoen/scenarigo by @zoncoen in https://github.com/scenarigo/scenarigo/pull/551
### Code Refactoring
- simplify code by using modernize command by @zoncoen in https://github.com/scenarigo/scenarigo/pull/550
### Dependency Upgrades
- chore(deps): bump golang.org/x/text from 0.23.0 to 0.24.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/546
- chore(deps): bump google.golang.org/grpc from 1.71.0 to 1.71.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/544
- chore(deps): bump indirect modules by @scenarigo-bot in https://github.com/scenarigo/scenarigo/pull/553

## [v0.21.1](https://github.com/scenarigo/scenarigo/compare/v0.21.0...v0.21.1) - 2025-03-31
### Dependency Upgrades
- Update goccy/go-yaml to v1.17.1 by @goccy in https://github.com/scenarigo/scenarigo/pull/542

## [v0.21.0](https://github.com/scenarigo/scenarigo/compare/v0.20.0...v0.21.0) - 2025-03-26
### New Features
- feat(plugin): migrate automatically from zoncoen/scenarigo to scenarigo/scenarigo by @zoncoen in https://github.com/scenarigo/scenarigo/pull/530
### Bug Fixes
- fix(test): fix module name and version by @zoncoen in https://github.com/scenarigo/scenarigo/pull/522
- Fix enum equal for reserved or unknown value by @goccy in https://github.com/scenarigo/scenarigo/pull/526
### Dependency Upgrades
- chore(deps): bump actions/cache from 4.2.0 to 4.2.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/527
- chore(deps): bump github.com/goccy/go-yaml from 1.15.22 to 1.15.23 by @dependabot in https://github.com/scenarigo/scenarigo/pull/525
- chore(deps): bump github.com/spf13/cobra from 1.8.1 to 1.9.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/524
- chore(deps): bump github.com/google/go-cmp from 0.6.0 to 0.7.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/528
- chore(deps): bump actions/cache from 4.2.1 to 4.2.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/531
- chore(deps): bump google.golang.org/grpc from 1.70.0 to 1.71.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/532
- chore(deps): bump golang.org/x/mod from 0.23.0 to 0.24.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/535
- chore(deps): bump golang.org/x/text from 0.22.0 to 0.23.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/534
- chore(deps): bump golang.org/x/net from 0.35.0 to 0.36.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/538
- chore(deps): bump github.com/goccy/go-yaml from 1.15.23 to 1.16.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/539
- chore(deps): bump actions/cache from 4.2.2 to 4.2.3 by @dependabot in https://github.com/scenarigo/scenarigo/pull/540
- chore(deps): bump google.golang.org/protobuf from 1.36.5 to 1.36.6 by @dependabot in https://github.com/scenarigo/scenarigo/pull/541

## [v0.20.0](https://github.com/scenarigo/scenarigo/compare/v0.19.0...v0.20.0) - 2025-02-13
### New Features
- change module name from zoncoen/scenarigo to scenarigo/scenarigo by @zoncoen in https://github.com/scenarigo/scenarigo/pull/521

## [v0.19.0](https://github.com/scenarigo/scenarigo/compare/v0.18.0...v0.19.0) - 2025-02-12
### New Features
- Introduce nullish coalescing operator by @youxkei in https://github.com/scenarigo/scenarigo/pull/495
### Dependency Upgrades
- chore(deps): bump github.com/goccy/go-yaml from 1.15.15 to 1.15.17 by @dependabot in https://github.com/scenarigo/scenarigo/pull/505
- chore(deps): bump golang.org/x/text from 0.21.0 to 0.22.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/507
- chore(deps): bump golang.org/x/mod from 0.22.0 to 0.23.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/508
- chore(deps): bump google.golang.org/protobuf from 1.36.4 to 1.36.5 by @dependabot in https://github.com/scenarigo/scenarigo/pull/509
- chore(deps): bump github.com/goccy/go-yaml from 1.15.17 to 1.15.22 by @dependabot in https://github.com/scenarigo/scenarigo/pull/516

## [v0.18.0](https://github.com/scenarigo/scenarigo/compare/v0.17.3...v0.18.0) - 2025-01-29
### New Features
- add secrets field to define credential variables by @zoncoen in https://github.com/scenarigo/scenarigo/pull/414
- always update toolchain directive to build plugins with the go version used to build scenarigo by @zoncoen in https://github.com/scenarigo/scenarigo/pull/421
- add verbose flag to "plugin" sub-command by @zoncoen in https://github.com/scenarigo/scenarigo/pull/454
- enable to create protocol buffer messages dynamically from proto files by @zoncoen in https://github.com/scenarigo/scenarigo/pull/457
- add protocol option by @zoncoen in https://github.com/scenarigo/scenarigo/pull/477
- enable to use go.work for building plugins by @zoncoen in https://github.com/scenarigo/scenarigo/pull/499
### Bug Fixes
- fix: keep orders of protocol options by @zoncoen in https://github.com/scenarigo/scenarigo/pull/480
- Fix parsing of template contains new line char by @goccy in https://github.com/scenarigo/scenarigo/pull/500
### Dependency Upgrades
- chore(deps): bump google.golang.org/grpc from 1.63.0 to 1.63.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/412
- chore(deps): bump golang.org/x/net from 0.21.0 to 0.23.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/415
- chore(deps): bump golang.org/x/text from 0.14.0 to 0.15.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/417
- chore(deps): bump google.golang.org/protobuf from 1.33.0 to 1.34.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/418
- chore(deps): bump github.com/fatih/color from 1.16.0 to 1.17.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/419
- chore(deps): bump google.golang.org/grpc from 1.63.2 to 1.64.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/420
- chore(deps): bump golang.org/x/text from 0.15.0 to 0.16.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/424
- chore(deps): bump golang.org/x/mod from 0.17.0 to 0.18.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/423
- chore(deps): bump google.golang.org/protobuf from 1.34.1 to 1.34.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/425
- chore(deps): bump golang.ort/x/* to the latest by @zoncoen in https://github.com/scenarigo/scenarigo/pull/428
- chore(deps): bump github.com/spf13/cobra from 1.8.0 to 1.8.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/430
- chore(deps): bump github.com/vektah/gqlparser/v2 from 2.5.1 to 2.5.14 in /scripts/cross-build by @dependabot in https://github.com/scenarigo/scenarigo/pull/426
- chore(deps): bump indirect modules by @zoncoen in https://github.com/scenarigo/scenarigo/pull/437
- chore(deps): bump github.com/goccy/go-yaml from 1.11.3 to 1.12.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/433
- chore(deps): bump golang.org/x/mod from 0.18.0 to 0.20.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/435
- chore(deps): bump golang.org/x/sync from 0.7.0 to 0.8.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/436
- chore(deps): bump actions/checkout from 3 to 4 by @dependabot in https://github.com/scenarigo/scenarigo/pull/441
- chore(deps): bump google.golang.org/grpc from 1.64.0 to 1.65.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/431
- chore(deps): bump golang.org/x/text from 0.16.0 to 0.17.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/442
- chore(deps): bump google.golang.org/grpc from 1.65.0 to 1.66.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/445
- chore(deps): bump golang.org/x/mod from 0.20.0 to 0.21.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/447
- chore(deps): bump golang.org/x/text from 0.17.0 to 0.19.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/451
- chore(deps): bump google.golang.org/grpc from 1.66.0 to 1.67.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/456
- chore(deps): bump google.golang.org/protobuf from 1.34.2 to 1.35.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/452
- chore(deps): bump github.com/fatih/color from 1.17.0 to 1.18.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/453
- Update goccy/go-yaml to v1.15.12 by @goccy in https://github.com/scenarigo/scenarigo/pull/476
- chore(deps): bump github.com/jhump/protoreflect from 1.16.0 to 1.17.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/469
- chore(deps): bump golang.org/x modules by @zoncoen in https://github.com/scenarigo/scenarigo/pull/478
- chore(deps): bump codecov/codecov-action from 4 to 5 by @dependabot in https://github.com/scenarigo/scenarigo/pull/465
- chore(deps): bump goreleaser/goreleaser-action from 5 to 6 by @dependabot in https://github.com/scenarigo/scenarigo/pull/422
- chore(deps): bump github.com/goccy/go-yaml from 1.15.12 to 1.15.13 by @dependabot in https://github.com/scenarigo/scenarigo/pull/484
- chore(deps): bump google.golang.org/protobuf from 1.36.0 to 1.36.1 by @dependabot in https://github.com/scenarigo/scenarigo/pull/485
- chore(deps): bump google.golang.org/grpc from 1.67.1 to 1.69.2 by @dependabot in https://github.com/scenarigo/scenarigo/pull/479
- chore(deps): bump google.golang.org/grpc from 1.69.2 to 1.70.0 by @dependabot in https://github.com/scenarigo/scenarigo/pull/496
- chore(deps): bump google.golang.org/protobuf from 1.36.1 to 1.36.4 by @dependabot in https://github.com/scenarigo/scenarigo/pull/497
- chore(deps): bump github.com/goccy/go-yaml from 1.15.13 to 1.15.15 by @dependabot in https://github.com/scenarigo/scenarigo/pull/491

## [v0.17.3] - 2024-04-14
### Bug Fixes
- **release:** ensure the Docker image exists ([#411](https://github.com/scenarigo/scenarigo/issues/411))

## [v0.17.2] - 2024-03-21
### Features
- add an option to output test summary at last ([#395](https://github.com/scenarigo/scenarigo/issues/395))

## [v0.17.1] - 2024-02-26
### Bug Fixes
- **assert:** fix retry failure if using left arrow functions for assertion
- **assert:** show the correct error position even when using left arrow functions
- **assert:** don't wrap nil error to fix notContains

### Features
- bump the minimum go version
- **plugin:** set GOTOOLCHAIN env for building plugins

## [v0.17.0] - 2024-01-26
### Bug Fixes
- **assert:** fix errors when using assert.(and|or)
- **template:** convert into string in implicit concatenation

### Features
- **errors:** allow adding path index
- **grpc:** enable querying by protobuf struct tag
- **grpc:** enable to access metadata etc. via the request/response variable
- **http:** enable to access header etc. via the request/response variable

### BREAKING CHANGE

template.Executefunction requires a context.Context value as an argument to avoid a goroutine leak.

## [v0.16.2] - 2023-11-02
### Bug Fixes
- **template:** don't convert int to string

## [v0.16.1] - 2023-11-01
### Features
- **grpc:** dump invalid utf8 strings as hex

## [v0.16.0] - 2023-10-24
### Bug Fixes
- don't panic if the protocol is empty

### Features
- add continueOnError to prevent failure due to step errors
- add if field for controlling step running
- allow to access results of each step
- enable to assert by template string expressions
- cancel request contexts after each step
- **assert:** enable to pass custom equalers
- **config:** add global variables
- **template:** add size() function
- **template:** allow to call values having Call method as a function
- **template:** allow '$' identifier

### BREAKING CHANGE

assert.Build function requires a context.Context value as an argument to avoid a goroutine leak.

## [v0.15.1] - 2023-09-15
### Code Refactoring
- remove workaround

## [v0.15.0] - 2023-09-06
### Bug Fixes
- **plugin:** setup plugins in the order in which they are registered
- **schema:** add a workaround to avoid failing to load scenarios
- **template:** check overflow
- **template:** evaluate only an expression that matched the condition

### Code Refactoring
- add OrderedMap

### Features
- add dump sub-command
- add ytt integration
- add input config
- **grpc:** contain response status in log
- **template:** add time and duration type
- **template:** add bytes type

## [v0.14.2] - 2023-03-03
- bump up the version of dependent modules

## [v0.14.1] - 2023-02-27
### Features
- **schema:** add Comments field

## [v0.14.0] - 2023-02-20
### Bug Fixes
- pass bound variables to the next step
- fix to filter correctly even if / is included in subtest names
- filter test by -run flag of go test
- **plugin:** make RegisterSetup() not cause an error if called in tests

### Code Refactoring
- **reporter:** change FromT implementation

### Features
- change retry unit from request to entire step
- **http:** add Accept-Encoding header by default
- **http:** enable decoding of response bodies with character encodings other than utf-8
- **http:** add text/html unmarshaler

## [v0.13.2] - 2022-12-16
- bump up the version of dependent modules

## [v0.13.1] - 2022-12-15
- bump up the version of dependent modules

## [v0.13.0] - 2022-12-08
### Bug Fixes
- enable to specify report paths by absolute path
- fix generate CREDITS workflow

### Features
- enable to read config from stdin
- enable to marshal schema.Config to YAML
- **errors:** change error message format

## [v0.12.8] - 2022-10-18
### Bug Fixes
- don't bind vars if included scenario failed

## [v0.12.7] - 2022-09-27
### Features
- **template:** enable to call methods

## [v0.12.6] - 2022-09-13
### Features
- enable to specify step timeout
- **grpc:** enable to use template in error details
- **http:** make method name case-insensitive

## [v0.12.5] - 2022-08-22
### Bug Fixes
- **plugin:** go mod tidy with -compat option

## [v0.12.4] - 2022-07-25
### Bug Fixes
- **plugin:** enable to replace modules to local paths
- **plugin:** keep replace directives

## [v0.12.3] - 2022-07-21
### Bug Fixes
- **plugin:** remove plugin modules from the cache
- **plugin:** check remote module source versions

## [v0.12.2] - 2022-07-20
### Bug Fixes
- **mock:** fix nil error bug
- **plugin:** force all plugins to use the same version of package

### Code Refactoring
- fix maintidx error
- fix cyclop error

## [v0.12.1] - 2022-06-26
### Bug Fixes
- **release:** reduce target Go versions

## [v0.12.0] - 2022-06-13
### Bug Fixes
- **plugin:** suppress unnecessary plugin build logs
- **plugin:** don't use "main" as module name

### Features
- **template:** allow functions to return an error

## [v0.11.2] - 2022-04-26
### Bug Fixes
- **plugin:** allow specifying sub directories of remote modules as src

## [v0.11.1] - 2022-04-18
### Bug Fixes
- print error if fail to open plugin
- **doc:** setup field was deprecated

## [v0.11.0] - 2022-04-15
### Bug Fixes
- **plugin:** fix issue with plugin build failure in Go1.18

### Features
- enable to marshal scenarios into YAML
- **mock:** enable to assert request
- **template:** allow writing left arrow function call in map syntax
- **template:** enable to use template in map keys
- **template:** enable to escape { by \

## [v0.10.0] - 2022-01-31
### Bug Fixes
- update the go directive of go.mod
- **plugin:** use the same module version as scenarigo for building plugins

### BREAKING CHANGE

This package requires Go 1.17 or later.

## [v0.9.0] - 2021-12-03
### Bug Fixes
- **errors:** Errors returns nil if no errors

### Code Refactoring
- use yaml.PathBuilder to specify the pos

### Features
- add setup feature
- add "scenarigo plugin list" command
- add "scenarigo config validate" command
- add plugin sub-command
- **plugin:** enable registration of setup functions to be executed for each scenario
- **plugin:** enable to build plugin from remote "go gettable" src
- **template:** add bool literals

## [v0.8.1] - 2021-09-27
### Bug Fixes
- add workaround to avoid the bug of Go 1.17

### Code Refactoring
- export functions

### Features
- list command refers to the configuration file
- remove blank lines from logs

### BREAKING CHANGE

"file" and "verbose" options are removed from the list sub-command.

## [v0.8.0] - 2021-09-08
### Bug Fixes
- enable CGO on release build
- **query:** do not extract by the inline field name
- **template:** fix a bug by nil struct field
- **template:** marshal variables to YAML in LAF arguments
- **template:** keep the original memory address
- **template:** marshal LAF arguments with indent

### Features
- enable cross compile with CGO
- **grpc:** loose type checking for equaler
- **template:** execute templates of data
- **version:** get version from build info

## [v0.7.0] - 2021-07-30
### Bug Fixes
- **assert:** fix the assertion operators
- **assert:** fix the logic to compare Go protobuf APIv2 messages
- **grpc:** rename body field to message
- **query:** don't access unexported field

### Code Refactoring
- don't use ioutil package

### Features
- change default configuration filename
- enable to set configurations by file
- add WithConfig option
- colorize outputs
- support NO_COLOR standard
- enable strictly check on request field
- use Go protobuf APIv2
- **assert:** enable to change the behavior of equal assertion
- **query:** allow accessing anonymous fields

### Performance Improvements
- reuse parsed AST node to print error tokens

### BREAKING CHANGE

This package requires Go 1.16 or later.

## [v0.6.3] - 2021-04-08
### Bug Fixes
- enable to bind vars defined in the included scenario

## [v0.6.2] - 2021-04-07
### Bug Fixes
- **plugin:** avoid the error caused by loading plugins concurrently ([#78](https://github.com/scenarigo/scenarigo/issues/78))

### Code Refactoring
- **assert:** remove query from arguments

### Features
- **assert:** add length assertion
- **assert:** add greaterThan/greaterThanOrEqual/lessThan/lessThanOrEqual ([#77](https://github.com/scenarigo/scenarigo/issues/77))
- **reporter:** enable to generate test report ([#83](https://github.com/scenarigo/scenarigo/issues/83))
- **reporter:** include the execution time of sub-tests ([#82](https://github.com/scenarigo/scenarigo/issues/82))

## [v0.6.1] - 2021-01-14
### Bug Fixes
- **template:** don't convert invalid values to avoid panic

## [v0.6.0] - 2021-01-12
### Bug Fixes
- **template:** enable to set to pointer values

### Features
- export RunScenario function
- add WithScenariosFromReader option
- allow template in header assertion
- **assert:** add regexp function
- **context:** add ScenarioFilePath

## [v0.5.1] - 2020-10-23
### Bug Fixes
- **template:** restore funcs in args of left arrow function

### Features
- **assert:** add "and" function

## [v0.5.0] - 2020-10-05
### Features
- **assert:** add "or" function
- **expect:** enable strict option when decoding yaml for expect to prevent field misplacement ([#59](https://github.com/scenarigo/scenarigo/issues/59))
- **grpc:** allow using a template as code and msg
- **http:** allow using a template as code

## [v0.4.0] - 2020-09-02
### Bug Fixes
- register errdetails proto messages to unmarshal Any
- **expect:** use the default assertion if no expect ([#55](https://github.com/scenarigo/scenarigo/issues/55))
- **template:** avoid to panic ([#54](https://github.com/scenarigo/scenarigo/issues/54))

### Features
- **cmd:** add list sub-command ([#51](https://github.com/scenarigo/scenarigo/issues/51))

## [v0.3.3] - 2020-06-17
### Bug Fixes
- **core:** add generated files to avoid the import error ([#41](https://github.com/scenarigo/scenarigo/issues/41))
- **deps:** update YAML library ( v1.7.12 => v1.7.15 ) ([#47](https://github.com/scenarigo/scenarigo/issues/47))
- **deps:** update YAML library ( v1.7.10 => v1.7.11 ) ([#42](https://github.com/scenarigo/scenarigo/issues/42))
- **deps:** update YAML library to fix a bug ( v1.7.9 => v1.7.10 ) ([#40](https://github.com/scenarigo/scenarigo/issues/40))
- **template:** fix processing for variadic arguments of function ([#48](https://github.com/scenarigo/scenarigo/issues/48))

## [v0.3.2] - 2020-06-15
### Bug Fixes
- **deps:** update YAML library to fix a bug ( v1.7.8 => v1.7.9 ) ([#39](https://github.com/scenarigo/scenarigo/issues/39))

## [v0.3.1] - 2020-06-12
### Bug Fixes
- **core:** fix ctx.Response() for http protocol ([#35](https://github.com/scenarigo/scenarigo/issues/35))
- **errors:** fix incorrect line number in YAML source ([#38](https://github.com/scenarigo/scenarigo/issues/38))

## [v0.3.0] - 2020-06-11
### Features
- **core:** support to output error with YAML ([#33](https://github.com/scenarigo/scenarigo/issues/33))

## [v0.2.0] - 2020-06-03
### Code Refactoring
- **core:** replace YAML libraries to goccy/go-yaml ([#31](https://github.com/scenarigo/scenarigo/issues/31))

### Features
- **core:** read YAML files only as scenarios ([#28](https://github.com/scenarigo/scenarigo/issues/28))
- **grpc:** enable to check header/trailer metadata of gRPC response ([#29](https://github.com/scenarigo/scenarigo/issues/29))
- **http:** enable to check HTTP response headers ([#30](https://github.com/scenarigo/scenarigo/issues/30))

### BREAKING CHANGE

change protocl.Protocol interface

## v0.1.0 - 2020-05-17
- first release


[v0.17.3]: https://github.com/scenarigo/scenarigo/compare/v0.17.2...v0.17.3
[v0.17.2]: https://github.com/scenarigo/scenarigo/compare/v0.17.1...v0.17.2
[v0.17.1]: https://github.com/scenarigo/scenarigo/compare/v0.17.0...v0.17.1
[v0.17.0]: https://github.com/scenarigo/scenarigo/compare/v0.16.2...v0.17.0
[v0.16.2]: https://github.com/scenarigo/scenarigo/compare/v0.16.1...v0.16.2
[v0.16.1]: https://github.com/scenarigo/scenarigo/compare/v0.16.0...v0.16.1
[v0.16.0]: https://github.com/scenarigo/scenarigo/compare/v0.15.1...v0.16.0
[v0.15.1]: https://github.com/scenarigo/scenarigo/compare/v0.15.0...v0.15.1
[v0.15.0]: https://github.com/scenarigo/scenarigo/compare/v0.14.2...v0.15.0
[v0.14.2]: https://github.com/scenarigo/scenarigo/compare/v0.14.1...v0.14.2
[v0.14.1]: https://github.com/scenarigo/scenarigo/compare/v0.14.0...v0.14.1
[v0.14.0]: https://github.com/scenarigo/scenarigo/compare/v0.13.2...v0.14.0
[v0.13.2]: https://github.com/scenarigo/scenarigo/compare/v0.13.1...v0.13.2
[v0.13.1]: https://github.com/scenarigo/scenarigo/compare/v0.13.0...v0.13.1
[v0.13.0]: https://github.com/scenarigo/scenarigo/compare/v0.12.8...v0.13.0
[v0.12.8]: https://github.com/scenarigo/scenarigo/compare/v0.12.7...v0.12.8
[v0.12.7]: https://github.com/scenarigo/scenarigo/compare/v0.12.6...v0.12.7
[v0.12.6]: https://github.com/scenarigo/scenarigo/compare/v0.12.5...v0.12.6
[v0.12.5]: https://github.com/scenarigo/scenarigo/compare/v0.12.4...v0.12.5
[v0.12.4]: https://github.com/scenarigo/scenarigo/compare/v0.12.3...v0.12.4
[v0.12.3]: https://github.com/scenarigo/scenarigo/compare/v0.12.2...v0.12.3
[v0.12.2]: https://github.com/scenarigo/scenarigo/compare/v0.12.1...v0.12.2
[v0.12.1]: https://github.com/scenarigo/scenarigo/compare/v0.12.0...v0.12.1
[v0.12.0]: https://github.com/scenarigo/scenarigo/compare/v0.11.2...v0.12.0
[v0.11.2]: https://github.com/scenarigo/scenarigo/compare/v0.11.1...v0.11.2
[v0.11.1]: https://github.com/scenarigo/scenarigo/compare/v0.11.0...v0.11.1
[v0.11.0]: https://github.com/scenarigo/scenarigo/compare/v0.10.0...v0.11.0
[v0.10.0]: https://github.com/scenarigo/scenarigo/compare/v0.9.0...v0.10.0
[v0.9.0]: https://github.com/scenarigo/scenarigo/compare/v0.8.1...v0.9.0
[v0.8.1]: https://github.com/scenarigo/scenarigo/compare/v0.8.0...v0.8.1
[v0.8.0]: https://github.com/scenarigo/scenarigo/compare/v0.7.0...v0.8.0
[v0.7.0]: https://github.com/scenarigo/scenarigo/compare/v0.6.3...v0.7.0
[v0.6.3]: https://github.com/scenarigo/scenarigo/compare/v0.6.2...v0.6.3
[v0.6.2]: https://github.com/scenarigo/scenarigo/compare/v0.6.1...v0.6.2
[v0.6.1]: https://github.com/scenarigo/scenarigo/compare/v0.6.0...v0.6.1
[v0.6.0]: https://github.com/scenarigo/scenarigo/compare/v0.5.1...v0.6.0
[v0.5.1]: https://github.com/scenarigo/scenarigo/compare/v0.5.0...v0.5.1
[v0.5.0]: https://github.com/scenarigo/scenarigo/compare/v0.4.0...v0.5.0
[v0.4.0]: https://github.com/scenarigo/scenarigo/compare/v0.3.3...v0.4.0
[v0.3.3]: https://github.com/scenarigo/scenarigo/compare/v0.3.2...v0.3.3
[v0.3.2]: https://github.com/scenarigo/scenarigo/compare/v0.3.1...v0.3.2
[v0.3.1]: https://github.com/scenarigo/scenarigo/compare/v0.3.0...v0.3.1
[v0.3.0]: https://github.com/scenarigo/scenarigo/compare/v0.2.0...v0.3.0
[v0.2.0]: https://github.com/scenarigo/scenarigo/compare/v0.1.0...v0.2.0
