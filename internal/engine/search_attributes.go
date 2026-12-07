package engine

import (
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
)

var (
	saProject = temporal.NewSearchAttributeKeyKeyword(SAProject)
	saTaskID  = temporal.NewSearchAttributeKeyKeyword(SATaskID)
	saOwner   = temporal.NewSearchAttributeKeyKeyword(SAOwner)
	saPhase   = temporal.NewSearchAttributeKeyKeyword(SAPhase)
	saDue     = temporal.NewSearchAttributeKeyTime(SADue)
)

// searchAttributeTypes is what I register on the namespace at startup.
var searchAttributeTypes = map[string]enumspb.IndexedValueType{
	SAProject: enumspb.INDEXED_VALUE_TYPE_KEYWORD,
	SATaskID:  enumspb.INDEXED_VALUE_TYPE_KEYWORD,
	SAOwner:   enumspb.INDEXED_VALUE_TYPE_KEYWORD,
	SAPhase:   enumspb.INDEXED_VALUE_TYPE_KEYWORD,
	SADue:     enumspb.INDEXED_VALUE_TYPE_DATETIME,
}
