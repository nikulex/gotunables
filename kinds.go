package tunables

import "reflect"

type groupKind string

const (
	kindRule    groupKind = "rule"
	kindFeature groupKind = "feature"
)

type kinded interface{ groupKind() groupKind }

func kindOf(t reflect.Type) groupKind {
	if k, ok := reflect.Zero(t).Interface().(kinded); ok {
		return k.groupKind()
	}
	return ""
}
