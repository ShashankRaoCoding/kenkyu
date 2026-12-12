package ui

import (
	"html/template"
	"strconv"
)

// bookmarkletJS runs on the page the user is reading. It collects the
// citation meta tags (Highwire citation_*, Dublin Core, PRISM; the long
// citation_reference list is left out) and opens kensen's "Add a paper"
// form with them, where lookup.FromPage reads them. kensen never fetches
// the page, so publishers that block programs or need an institutional
// login still work. Nothing is saved until the user presses Add.
//
// Keep it free of '%': browsers URL-decode a javascript: address before
// running it.
const bookmarkletJS = `const k=e=>e.getAttribute('name')||e.getAttribute('property')||'';` +
	`const m=[...document.querySelectorAll('meta[name],meta[property]')]` +
	`.filter(e=>/^(citation_|dc\.|dcterms\.|prism\.|bepress_citation_)/i.test(k(e))&&!/^citation_reference/i.test(k(e)))` +
	`.map(e=>e.outerHTML).join('');` +
	`const u=BASE+'/papers/new?from='+encodeURIComponent(location.href)+'&meta='+encodeURIComponent(m);` +
	`window.open(u,'_blank')||(location.href=u);`

// Bookmarklet returns the javascript: address of the "+ kensen" bookmark for
// a kensen served at base, e.g. "http://127.0.0.1:8406".
func Bookmarklet(base string) string {
	// Everything sits inside one function so clicking twice on the same
	// page does not redeclare BASE, and the bookmark returns undefined
	// (anything else would replace the page).
	return "javascript:(()=>{const BASE=" + strconv.Quote(base) + ";" + bookmarkletJS + "})()"
}

// bookmarkletURL marks the bookmarklet as safe for an href. html/template
// otherwise replaces javascript: addresses with "#ZgotmplZ"; this one is
// built only from the constant above and kensen's own address.
func bookmarkletURL(base string) template.URL {
	return template.URL(Bookmarklet(base))
}
