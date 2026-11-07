package app

import "github.com/yetone/alma/desktop-native/internal/api"

// xiaohongshu-import-cookies (main.ts) sets each valid cookie in every
// session in turn and awaits each set: the first one that fails throws
// out of the loop, so the import stops there and answers
// {success: false, error: String(error)} — the cookies before it stay
// set, the rest are never tried. The native loop went on past failures
// and reported success when any cookie landed.
//
// fxCkImportSet runs the sets that way: the sign-in store, then the tool
// store, per cookie. It returns how many cookies every store took, the
// index of the cookie it stopped at (-1 when none failed) and the error.
// The tool partition (and so the server's tool jar) then holds
// valid[:stop]: Electron's tool session is set after the default one.
func fxCkImportSet(signIn, tool brCkStore, valid []api.BrToolCookie) (count, stop int, err error) {
	for i, c := range valid {
		mc := brCkFromEditor(c)
		for _, s := range []brCkStore{signIn, tool} {
			if s == nil {
				continue
			}
			if err := s.Set(mc); err != nil {
				return count, i, err
			}
		}
		count++
	}
	return count, -1, nil
}
