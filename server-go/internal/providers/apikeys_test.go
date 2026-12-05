package providers

import (
	"reflect"
	"testing"
)

func TestSplitAPIKeys(t *testing.T) {
	if got := SplitAPIKeys(" sk-a, sk-b\nsk-c,,sk-a \r\n"); !reflect.DeepEqual(got, []string{"sk-a", "sk-b", "sk-c"}) {
		t.Fatalf("got %q", got)
	}
	if MultipleAPIKeys("sk-a") || MultipleAPIKeys("sk-a,") || !MultipleAPIKeys("sk-a,sk-b") {
		t.Fatal("MultipleAPIKeys")
	}
	if PrimaryAPIKey("sk-a,sk-b") != "sk-a" || PrimaryAPIKey("") != "" || PrimaryAPIKey("sk-x") != "sk-x" {
		t.Fatal("PrimaryAPIKey")
	}
}
