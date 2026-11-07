package main

import (
	"flag"

	"github.com/romanitalian/paytriage/internal/llm"
)

// llmFlags configure the local generator for ask and eval.
type llmFlags struct {
	model string
	think bool
}

func (f *llmFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.model, "model", llm.NewClient().Model, "Ollama model for answers")
	fs.BoolVar(&f.think, "think", false, "let a thinking model reason first (slower)")
}

func (f *llmFlags) client() *llm.Client {
	c := llm.NewClient()
	c.Model, c.Think = f.model, f.think
	return c
}
