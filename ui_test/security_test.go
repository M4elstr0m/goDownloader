package uitest

import "testing"

func TestHostileFileNamesAreShownAsText(t *testing.T) {
	p := newPage(t)
	p.grabAndStart(p.fileURL("/files/%3Cimg%20src=x%20onerror=window.__xss=1%3E%3Cb%3Eboom.bin"))
	p.waitJS(`document.querySelectorAll('#panel-downloads tr.link').length === 1`)
	p.waitJS(`document.querySelector('#panel-downloads tr.link .name').textContent.includes('boom')`)
	p.waitJS(`!window.__xss && !document.querySelector('#panel-downloads tr.link img[onerror]') && !document.querySelector('#panel-downloads tr.link b')`)
}
