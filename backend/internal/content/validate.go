package content

// Check is what the copy is checked against: the brief's facts and the worst-case
// render of its audience.
type Check struct {
	Brief  Facts
	Render RenderContext
}

// Validate runs every check that copy must pass, whoever wrote it (FR-CNT-01..07,
// FR-CNT-03). It returns every problem, in field order, or nil. The limits are counted
// only when the template is sound, since a malformed placeholder would render wrong.
func Validate(c Content, chk Check) []Problem {
	var out []Problem
	out = append(out, checkShape(c)...)
	template := checkTemplate(c)
	out = append(out, template...)
	out = append(out, checkLinks(c)...)
	out = append(out, checkFacts(c, chk.Brief)...)
	if len(template) == 0 {
		out = append(out, checkLimits(c, chk.Render)...)
	}
	return sortByField(out)
}

// sortByField orders problems by the stream order of their fields, keeping the order
// of the checks within a field.
func sortByField(ps []Problem) []Problem {
	if len(ps) == 0 {
		return nil
	}
	out := make([]Problem, 0, len(ps))
	for _, f := range Fields {
		for _, p := range ps {
			if p.Field == f {
				out = append(out, p)
			}
		}
	}
	return out
}
