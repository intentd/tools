// Package condition is a test against a data map: a dot path and how its
// value must compare (equals, min, regex, typeOf, …), or a clock window
// (time, dayOfWeek, cron). Lists combine as when (all must pass) and or (one
// must pass).
//
//	when:
//	  - field: spec.environment
//	    equals: production
//	or:
//	  - field: spec.tier
//	    equals: gold
//	  - field: spec.replicas
//	    greaterThan: 3
//
// Values keep their YAML types and compare as them. A field or comparison
// value written as an expression ({{ }} or ${ }) is resolved by the
// Evaluator the caller passes. Compare holds the comparison, so other
// declarations that compare a value the same way (a validation rule, a text
// assertion) embed it.
package condition
