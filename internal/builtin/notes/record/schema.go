package record

import "encoding/json"

// The shapes the small Claude has to reply in (claude -p --json-schema), so the
// record's layout is drawn by InOut and can't drift. Word for word from the
// floatterm's SCHEMA and ASK_SCHEMA, keys in the order they're written there.

// DossierSchema is the shape of a tab's record.
var DossierSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"title":{"type":"string"},` +
	`"summary":{"type":"string"},` +
	`"now":{"type":"string"},` +
	`"hashtags":{"type":"array","items":{"type":"string"},"maxItems":10},` +
	`"tasks":{"type":"array","items":{"type":"object","properties":{` +
	`"name":{"type":"string"},` +
	`"state":{"type":"string","enum":["done","in_progress","pending","blocked"]},` +
	`"detail":{"type":"string"}},` +
	`"required":["name","state"]}},` +
	`"links":{"type":"array","items":{"type":"object","properties":{` +
	`"title":{"type":"string"},` +
	`"url":{"type":"string","pattern":"^https?://"},` +
	`"note":{"type":"string"}},` +
	`"required":["title","url","note"]}},` +
	`"decisions":{"type":"array","items":{"type":"string"}},` +
	`"details":{"type":"array","items":{"type":"string"}},` +
	`"for_you":{"type":"string"},` +
	`"mark":{"type":"string","enum":["done","review","blocked","parked","none"]}},` +
	`"required":["title","summary","now","hashtags","tasks","links","decisions","details","for_you","mark"]}`)

// AskSchema is the shape of an Ask's answer card.
var AskSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"title":{"type":"string"},` +
	`"question":{"type":"string"},` +
	`"answer":{"type":"string"},` +
	`"follow_ups":{"type":"array","items":{"type":"string"},"maxItems":2},` +
	`"now":{"type":"string"},` +
	`"for_you":{"type":"string"},` +
	`"mark":{"type":"string","enum":["done","review","blocked","parked","none"]}},` +
	`"required":["title","question","answer","follow_ups","now","for_you","mark"]}`)
