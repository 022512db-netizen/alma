package herdr

import "github.com/yetone/alma/server-go/internal/jsonx"

// ccGet is v[k] for a JSON object v, nil for anything else.
func ccGet(v any, k string) any {
	o, _ := v.(*jsonx.Object)
	if o == nil {
		return nil
	}
	return o.Val(k)
}
