package uitest

import "testing"

func TestProgressTicksOnlyTouchTheRowsThatChanged(t *testing.T) {
	p := newPage(t)
	p.eval(`(() => {
	  const s = window.__godl.store;
	  for (let i = 1; i <= 400; i++) s.links.set(i, {id: i, url: 'http://h.example/f' + i, name: 'file' + i + '.bin', package: 'Pack', host: 'h.example', state: 'downloading', size: 1e6, done: 1000, speed: 1e5, online: true, dest: '/tmp/f' + i, connections: 1});
	  for (const fn of s.listeners) fn();
	  document.querySelector('[data-testid=row-5]').__same = true;
	  document.querySelector('[data-testid=row-7]').__same = true;
	  s.links.set(7, {...s.links.get(7), done: 500000});
	  for (const fn of s.listeners) fn();
	  return true;
	})()`, nil)
	p.waitJS(`document.querySelector('[data-testid=row-5]').__same === true`)
	p.waitJS(`document.querySelector('[data-testid=row-7]').__same !== true && document.querySelector('[data-testid=row-7]').innerText.includes('50')`)

	p.eval(`(() => {
	  const s = window.__godl.store;
	  s.links.set(401, {...s.links.get(5), id: 401, name: 'extra.bin'});
	  for (const fn of s.listeners) fn();
	  return true;
	})()`, nil)
	p.waitJS(`!!document.querySelector('[data-testid=row-401]') && document.querySelectorAll('#panel-downloads tr.link').length === 401`)

	p.eval(`(() => {
	  const s = window.__godl.store;
	  s.links.delete(5);
	  for (const fn of s.listeners) fn();
	  return true;
	})()`, nil)
	p.waitJS(`!document.querySelector('[data-testid=row-5]') && document.querySelectorAll('#panel-downloads tr.link').length === 400`)
}
