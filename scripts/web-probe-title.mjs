// Browser tab titles on the index, on entry to a board, and after a rewrite.
import { writeFileSync } from 'node:fs';

const row = '<Item id="one">項目</Item>\n';
export const titleBoard = '<Title>計**画**</Title>\n' + row;

export async function checkTitle({ call, ev, sleep, check, reportOf, urlOf }) {
  const board = new URL(urlOf('title'));
  const link = JSON.stringify('a[href="' + board.pathname + '"]');
  async function expect(name, path, title, ready = 'true') {
    let actual;
    for (let i = 0; i < 60; i++) {
      actual = await ev(`return [location.pathname, document.title, !!(${ready})]`).catch(() => null);
      if (actual && actual[0] === path && actual[1] === title && actual[2]) {
        check(name, true, title);
        return;
      }
      await sleep(100);
    }
    throw new Error(name + ': expected ' + title + ' at ' + path + ', got ' + JSON.stringify(actual));
  }
  const index = (name) => expect(name, '/', 'pitboard', `document.querySelector(${link})`);
  const detail = (name, title) => expect(name, board.pathname, title, "document.querySelector('.board .rowbtn')");
  await call('Page.navigate', { url: board.href });
  await detail('title: direct board', '計画 — pitboard');
  await call('Page.navigate', { url: board.origin });
  await index('title: direct index');
  await ev(`document.querySelector(${link}).click()`);
  await detail('title: board from index', '計画 — pitboard');
  const report = reportOf('title');
  try {
    writeFileSync(report, '<Title>進捗</Title>\n' + row);
    await detail('title: live change', '進捗 — pitboard');
    writeFileSync(report, '<Title>** **</Title>\n' + row);
    await detail('title: blank', 'pitboard');
    writeFileSync(report, titleBoard);
    await detail('title: restored', '計画 — pitboard');
    writeFileSync(report, row);
    await detail('title: missing', 'pitboard');
    await ev('history.back()');
    await index('title: back to index');
  } finally {
    writeFileSync(report, titleBoard);
  }
}
