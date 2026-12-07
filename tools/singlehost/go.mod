// The single-host deployment gate (ADR-0024): reads
// infrastructure/single-host/compose.yaml and its environment templates and
// refuses what the ADR rules out, and checks a release file before a deploy
// swaps it in. Its own module, so a gate is never a dependency of what it gates.
module github.com/Yelethe1st/prepeet/tools/singlehost

go 1.26

require gopkg.in/yaml.v3 v3.0.1
