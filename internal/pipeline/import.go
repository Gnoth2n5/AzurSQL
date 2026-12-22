package pipeline

import (
	"fmt"
	"strconv"
	"strings"
)

// EvaluateCondition evaluates a Condition Gate expression against an actual metric string.
func EvaluateCondition(actual, op, expected string) (bool, error) {
	act := strings.TrimSpace(actual)
	exp := strings.TrimSpace(expected)
	switch strings.TrimSpace(op) {
	case "is_empty":
		return act == "", nil
	case "contains":
		return strings.Contains(strings.ToLower(act), strings.ToLower(exp)), nil
	case "==", "=":
		if af, err1 := strconv.ParseFloat(act, 64); err1 == nil {
			if ef, err2 := strconv.ParseFloat(exp, 64); err2 == nil {
				return af == ef, nil
			}
		}
		return strings.EqualFold(act, exp), nil
	case "!=":
		if af, err1 := strconv.ParseFloat(act, 64); err1 == nil {
			if ef, err2 := strconv.ParseFloat(exp, 64); err2 == nil {
				return af != ef, nil
			}
		}
		return !strings.EqualFold(act, exp), nil
	case ">", ">=", "<", "<=":
		af, err := strconv.ParseFloat(act, 64)
		if err != nil {
			return false, fmt.Errorf("condition actual value %q is not numeric", actual)
		}
		ef, err := strconv.ParseFloat(exp, 64)
		if err != nil {
			return false, fmt.Errorf("condition expected value %q is not numeric", expected)
		}
		switch op {
		case ">":
			return af > ef, nil
		case ">=":
			return af >= ef, nil
		case "<":
			return af < ef, nil
		case "<=":
			return af <= ef, nil
		}
	}
	return false, fmt.Errorf("unsupported condition operator %q", op)
}
