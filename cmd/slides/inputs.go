package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/go-filesystems/inflight"
	"github.com/go-slides/slides/internal/glob"
	"github.com/go-slides/slides/internal/serve"
)

// job is one deck to build.
type job struct {
	// path is the deck's file, "-" for standard input.
	path string
	// dir is the input directory the deck was found under (--input-dir), or
	// "" for a deck named on the command line.
	dir string
}

// base is where a deck's output goes, without its extension: next to the
// deck; or, for a deck found by --input-dir and an --output directory, the
// deck's path under the input directory, mirrored under the output directory
// (marp-cli's File.convert).
func (o *options) base(path string) string {
	if o.mirrorBase != "" {
		return o.mirrorBase
	}
	return strings.TrimSuffix(path, filepath.Ext(path))
}

// forJob returns the options for building j: a copy, which a build may
// change without the others seeing it.
func (o *options) forJob(j job) (*options, error) {
	c := *o
	if j.dir != "" && o.output != "" && o.output != "-" {
		rel, err := filepath.Rel(j.dir, j.path)
		if err != nil || !filepath.IsLocal(rel) {
			// never written outside the output directory
			return nil, fmt.Errorf("%s is not under the input directory %s", j.path, j.dir)
		}
		// The base is the deck's path without its extension. When that leaves
		// no name, or "." or ".." (the input directory itself, a deck named
		// "..md" or "..."), joining it under the output would clean it to the
		// output directory or its parent, and the build would write beside
		// the output instead of inside it.
		stem := strings.TrimSuffix(rel, filepath.Ext(rel))
		if name := filepath.Base(stem); stem == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("%s has no file name to mirror under %s", j.path, o.output)
		}
		c.mirrorBase = filepath.Join(o.output, stem)
		c.mirrored = true
		c.output = ""
	}
	return &c, nil
}

// findDecks returns the Markdown files under dir, sorted, without the ones
// in node_modules or under a dot (marp-cli's finder ignores them too). Links to
// directories are not followed; links to files are, when they lead to a file.
func findDecks(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // a directory that cannot be read has no decks to find
		}
		// Like marp-cli's glob, dot files and directories are not looked in,
		// and node_modules neither.
		if d.IsDir() {
			if p != dir && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !serve.IsMarkdown(d.Name()) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		out = append(out, p)
		return nil
	})
	slices.Sort(out)
	return out, err
}

// inputs lists the decks to build: the files named, a directory named as the
// Markdown files under it, a pattern as the files it matches, "-" as standard
// input; or, with --input-dir, the Markdown files under that directory. As
// in marp-cli, naming files together with an input directory is an error.
func (o *options) inputs(args []string) ([]job, error) {
	if o.inputDir != "" {
		if len(args) > 0 {
			return nil, errors.New("cannot pass files together with input directory")
		}
		root, err := filepath.Abs(o.inputDir)
		if err != nil {
			return nil, err
		}
		st, err := os.Stat(root)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("input directory %q is not found", root)
			}
			return nil, err
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("%q is not directory", root)
		}
		files, err := findDecks(root)
		if err != nil {
			return nil, err
		}
		jobs := make([]job, len(files))
		for i, f := range files {
			jobs[i] = job{path: f, dir: root}
		}
		return jobs, nil
	}
	var jobs []job
	seen := map[string]bool{}
	add := func(p string) {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if !seen[abs] {
			seen[abs] = true
			jobs = append(jobs, job{path: p})
		}
	}
	for _, a := range args {
		if a == "-" {
			if !seen["-"] {
				seen["-"] = true
				jobs = append(jobs, job{path: "-"})
			}
			continue
		}
		st, err := os.Stat(a)
		switch {
		case err == nil && st.IsDir():
			files, err := findDecks(a)
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				add(f)
			}
		case err == nil:
			add(a)
		default:
			// a pattern, as the shell would have expanded it
			if !glob.Magic(a) {
				add(a) // the build says what is wrong with it
				continue
			}
			// as marp-cli's fast-glob: *, ?, [a-z], {a,b} and ** (any
			// number of directories); no dot files, no node_modules
			matches, gerr := glob.Files(filepath.ToSlash(a))
			if gerr != nil {
				return nil, fmt.Errorf("%s: %w", a, gerr)
			}
			for _, m := range matches {
				add(m)
			}
		}
	}
	return jobs, nil
}

// workers is how many decks are built at once: --parallel, which is marp-cli's
// 5 by default, but never more than the machine has cores — a deck's own
// rendering already uses them — and one when the output is standard output,
// where two decks would interleave.
func (o *options) workers(jobs int) int {
	n := o.parallel
	if n <= 0 {
		n = 1
	}
	n = min(n, runtime.GOMAXPROCS(0), jobs)
	if o.output == "-" {
		n = 1
	}
	return max(n, 1)
}

// runJobs builds the decks, up to o.workers at once, as marp-cli's -P. Each
// build's messages are kept and printed as a block when it ends, so that they
// do not interleave; the errors are collected and none stops the others.
func runJobs(e env, o *options, jobs []job, build func(env, *options, job) error) error {
	n := o.workers(len(jobs))
	type result struct {
		j      job
		err    error
		stderr bytes.Buffer
	}
	// The fleet's shared scheduler runs the builds on n goroutines and hands
	// each to emit in the order of the command line: the messages of a deck
	// come out as one block, decks in order, whatever the builds' speeds. A
	// build's failure is its result, not an error of the run, so that no
	// failing deck stops the others.
	var results []*result
	runErr := inflight.Ordered(e.ctx, len(jobs), n,
		func(ctx context.Context, i int) (*result, error) {
			r := &result{j: jobs[i]}
			je := env{ctx: ctx, stdout: e.stdout, stderr: &r.stderr}
			if n == 1 {
				je.stderr = e.stderr
			}
			jo, err := o.forJob(r.j)
			if err == nil {
				err = build(je, jo, r.j)
			}
			r.err = err
			return r, nil
		},
		func(_ int, r *result) error {
			if n > 1 {
				io.Copy(e.stderr, &r.stderr)
			}
			results = append(results, r)
			return nil
		})
	var failed []string
	var first error
	for _, r := range results {
		if r.err != nil {
			if first == nil {
				first = r.err
			}
			failed = append(failed, fmt.Sprintf("%s: %v", r.j.path, r.err))
		}
	}
	switch {
	case first == nil:
		if runErr != nil {
			return runErr
		}
		return e.ctx.Err()
	case len(results) == 1 && len(jobs) == 1:
		return first
	}
	return fmt.Errorf("%d of %d decks failed:\n  %s", len(failed), len(jobs), strings.Join(failed, "\n  "))
}
