package providers

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Node's updateProviderModels forgets the image refusal of every
// availableModels entry with a capabilityOverrides key (any value) and a
// string id, before it checks the models array.
func TestEditedModelKeys(t *testing.T) {
	v, err := jsonx.Parse([]byte(`[{"id":"a","capabilityOverrides":{"vision":true}},{"id":"b"},{"id":"c","capabilityOverrides":null},{"id":5,"capabilityOverrides":{}},"x",null]`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := editedModelKeys("p1", v), []string{"p1:a", "p1:c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := editedModelKeys("p1", "nope"); got != nil {
		t.Fatalf("not an array: %v", got)
	}
}
