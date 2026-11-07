package app

func (a *App) z3CDPWebKit(b brIabTarget, method string, params map[string]any) (any, bool, error) {
	if z3CanInput(b.page) {
		if res, ok, err := z3CDPInput(b.page, method, params); ok {
			return res, true, err
		}
	}
	if res, ok, err := z3CDPEmulation(b, method, params); ok {
		return res, true, err
	}
	if res, ok, err := a.z3CDPMoreCall(b, method, params); ok {
		return res, true, err
	}
	return nil, false, nil
}
