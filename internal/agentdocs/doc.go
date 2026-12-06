// Package agentdocs holds the lints for the text I hand to agents: the root
// instructions, the architecture doc injected into every task prompt, the
// design docs and the persona files. Most rules that used to live as prose in
// those files are checked here instead. The rule checks in rules.go are plain
// functions, so packages that build prompts in Go can test their own text;
// nothing calls them at runtime.
package agentdocs
