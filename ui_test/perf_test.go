package uitest

import "testing"

func TestProgressTicksOnlyTouchTheRowsThatChanged(t *testing.T) {
	p := newPage(t)
	var res map[string]bool
	p.eval(`(() => {
	  const s = window.__godl.store;
	  const render = () => { for (const fn of s.listeners) fn(); };
	  const rows = () => document.querySelectorAll('#panel-downloads tr.link').length;
	  const out = {};
	  for (let i = 1; i <= 400; i++) s.links.set(i, {id: i, url: 'http://h.example/f' + i, name: 'file' + i + '.bin', package: 'Pack', host: 'h.example', state: 'downloading', size: 1e6, done: 1000, speed: 1e5, online: true, dest: '/tmp/f' + i, connections: 1});
	  render();
	  document.querySelector('[data-testid=row-5]').__same = true;
	  document.querySelector('[data-testid=row-7]').__same = true;
	  s.links.set(7, {...s.links.get(7), done: 500000});
	  render();
	  out.untouchedRowKept = document.querySelector('[data-testid=row-5]').__same === true;
	  out.changedRowReplaced = document.querySelector('[data-testid=row-7]').__same !== true && document.querySelector('[data-testid=row-7]').innerText.includes('50');
	  s.links.set(401, {...s.links.get(5), id: 401, name: 'extra.bin'});
	  render();
	  out.rowAdded = !!document.querySelector('[data-testid=row-401]') && rows() === 401;
	  s.links.delete(5);
	  render();
	  out.rowRemoved = !document.querySelector('[data-testid=row-5]') && rows() === 400;
	  return out;
	})()`, &res)
	for name, ok := range res {
		if !ok {
			t.Errorf("%s", name)
		}
	}
	if len(res) != 4 {
		t.Fatalf("%v", res)
	}
}
