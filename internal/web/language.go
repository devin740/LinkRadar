package web

import "github.com/devin740/LinkRadar/internal/app/search"

func validLanguage(l string) bool  { return search.ValidLanguage(l) }
func validTarget(c, p string) bool { return search.ValidTarget(c, p) }
