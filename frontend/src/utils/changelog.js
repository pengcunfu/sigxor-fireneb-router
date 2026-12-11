// 把 CHANGELOG.md 解析成「版本 → 分类 → 条目」三层结构。
//
// 只覆盖仓库里实际使用的写法：## [版本] - 日期、### 分类、- **标题**：正文，
// 正文中的 **粗体** 与 `代码` 拆成内联片段，交给模板按类型渲染。
export function parseChangelog(md) {
  const out = []
  let release = null
  let section = null

  for (const rawLine of String(md || '').split(/\r?\n/)) {
    const line = rawLine.trim()
    if (!line) continue

    const rel = line.match(/^##\s+\[([^\]]+)\](?:\s*-\s*(.+))?$/)
    if (rel) {
      release = { version: rel[1].trim(), date: (rel[2] || '').trim(), sections: [] }
      out.push(release)
      section = null
      continue
    }
    if (!release) continue

    const sec = line.match(/^###\s+(.+)$/)
    if (sec) {
      section = { title: sec[1].trim(), items: [] }
      release.sections.push(section)
      continue
    }
    // 跳过一级标题与版本间的说明文字。
    if (line.startsWith('# ')) continue

    if (line.startsWith('- ')) {
      if (!section) {
        section = { title: '', items: [] }
        release.sections.push(section)
      }
      section.items.push({ raw: line.slice(2).trim() })
      continue
    }
    // 续行并入上一条目。
    const last = section?.items[section.items.length - 1]
    if (last) last.raw += ' ' + line
  }

  return out.map((rel) => ({
    ...rel,
    sections: rel.sections
      .map((sec) => ({
        ...sec,
        items: sec.items.map((item) => inlineTokens(item.raw)).filter((tokens) => tokens.length),
      }))
      .filter((sec) => sec.title || sec.items.length),
  }))
}

// inlineTokens 把一行文本拆成普通 / 粗体 / 代码片段。
function inlineTokens(text) {
  const tokens = []
  const re = /\*\*([^*]+)\*\*|`([^`]+)`/g
  let last = 0
  let m
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) tokens.push({ type: 'text', text: text.slice(last, m.index) })
    if (m[1] !== undefined) tokens.push({ type: 'bold', text: m[1] })
    else tokens.push({ type: 'code', text: m[2] })
    last = m.index + m[0].length
  }
  if (last < text.length) tokens.push({ type: 'text', text: text.slice(last) })
  return tokens
}
