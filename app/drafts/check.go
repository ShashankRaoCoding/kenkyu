package drafts

import (
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/check"
	"github.com/ShashankRaoCoding/kenrei/store"
)

const maxSentences = 5000

// Check runs the argument checks (package check) on cited sentences. It
// answers with one list of diagnostics per sentence, in order.
func Check(st *store.Store, sentences []check.Sentence) ([][]check.Diagnostic, error) {
	if len(sentences) > maxSentences {
		return nil, problem.New(problem.TooLarge, "too many sentences")
	}
	out := make([][]check.Diagnostic, len(sentences))
	for i, s := range sentences {
		ds, err := check.Check(st, s)
		if err != nil {
			return nil, err
		}
		if ds == nil {
			ds = []check.Diagnostic{} // [] in JSON, not null
		}
		out[i] = ds
	}
	return out, nil
}
