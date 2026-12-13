package bib

import "testing"

const sample = `
@comment{This file was created with Mendeley; email me@example.com}
@string{natmeth = "Nature Methods"}

@article{Pratapa2020,
author = {Pratapa, Aditya and Jalihal, Amogh P. and Law, Jeffrey N. and Bharadwaj, Aditya and Murali, T. M.},
doi = {10.1038/s41592-019-0690-6},
journal = natmeth,
title = {{Benchmarking algorithms for gene regulatory network inference from single-cell transcriptomic data}},
year = {2020},
month = jan
}

@inproceedings{M{\"u}ller2019,
  author = "M{\"{u}}ller, J{\"o}rg and {World Health Organization}",
  title = "On {\em nested {braces}} and \textit{commands} -- with 50\% more",
  booktitle = {Proc. of Things},
  year = 2019,
  doi = {https://doi.org/10.1000/ABC.def}
}

@article{broken,
  title = {never closed
`

func TestParse(t *testing.T) {
	es, errs := Parse(sample)
	if len(es) != 2 {
		t.Fatalf("want 2 entries, got %d (%v)", len(es), errs)
	}
	if len(errs) != 1 {
		t.Errorf("want 1 error for the broken entry, got %v", errs)
	}
	p := ToPaper(es[0])
	if p.Citekey != "Pratapa2020" || p.Venue != "Nature Methods" || p.Year != "2020" {
		t.Errorf("paper 0 = %+v", p)
	}
	if p.Title != "Benchmarking algorithms for gene regulatory network inference from single-cell transcriptomic data" {
		t.Errorf("title = %q", p.Title)
	}
	if p.Authors != "Pratapa, Aditya; Jalihal, Amogh P.; Law, Jeffrey N.; Bharadwaj, Aditya; Murali, T. M." {
		t.Errorf("authors = %q", p.Authors)
	}
	if es[0].Get("month") != "January" {
		t.Errorf("month macro = %q", es[0].Get("month"))
	}

	q := ToPaper(es[1])
	if q.Citekey != `M{\"u}ller2019` {
		t.Errorf("key = %q", q.Citekey)
	}
	if q.Authors != "Müller, Jörg; World Health Organization" {
		t.Errorf("authors = %q", q.Authors)
	}
	if q.Title != "On nested braces and commands – with 50% more" {
		t.Errorf("title = %q", q.Title)
	}
	if q.DOI != "10.1000/abc.def" || q.Year != "2019" || q.Venue != "Proc. of Things" {
		t.Errorf("paper 1 = %+v", q)
	}
}

func TestCleanDoesNotEatCommands(t *testing.T) {
	if got := Clean(`\omega and \c{c} and \v{s} and \cite{x}`); got != "and ç and š and x" {
		t.Errorf("got %q", got)
	}
}
