package api

import (
	"net/http"
	"strconv"
)

// pageParam reads the page a list asks for, numbered from 1; the first when none is given.
func pageParam(r *http.Request) (int, error) {
	p := r.URL.Query().Get("page")
	if p == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(p)
	if err != nil || page < 1 {
		return 0, invalid(fieldErrors{"page": "Pages are numbered from 1."})
	}
	return page, nil
}

// pageOf is how many pages of size total items fill, with page moved back onto the last of
// them, so a list that shrank still shows something.
func pageOf(page int, total int64, size int) (clamped, pages int) {
	pages = int((total + int64(size) - 1) / int64(size))
	return min(page, max(pages, 1)), pages
}
