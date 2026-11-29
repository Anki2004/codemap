package parser

import (
	"slices"
	"testing"
)

func TestParsers(t *testing.T) {
	tests := []struct {
		name string
		lang string
		src  string
		want []string
	}{
		{
			name: "go",
			lang: "Go",
			src: `package main

import (
	"fmt"
	alias "example.com/x/y"
	_ "embed"
)
`,
			want: []string{"fmt", "example.com/x/y", "embed"},
		},
		{
			name: "python",
			lang: "Python",
			src: `import os, sys as system
import a.b.c  # trailing comment
from . import utils
from ..models import User
from pkg.sub import (x, y)
important = "not an import"
`,
			want: []string{"os", "sys", "a.b.c", ".", "..models", "pkg.sub"},
		},
		{
			name: "javascript",
			lang: "JavaScript",
			src: `import React from 'react';
import { a, b } from "./local";
import './style.css';
export * from '../shared';
const fs = require('fs');
const lazy = () => import('./lazy');
const x = 'not an import';
`,
			want: []string{"react", "./local", "./style.css", "../shared", "fs", "./lazy"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := ForLanguage(tt.lang)
			if p == nil {
				t.Fatalf("no parser for %s", tt.lang)
			}
			got, err := p.Imports("test", []byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			// Order does not matter for the graph, so compare sorted copies.
			slices.Sort(got)
			want := slices.Clone(tt.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}

func TestForLanguageUnknown(t *testing.T) {
	if ForLanguage("Brainfuck") != nil {
		t.Error("expected nil for unsupported language")
	}
}