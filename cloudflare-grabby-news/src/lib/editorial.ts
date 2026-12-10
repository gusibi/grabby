// Keep the clause rules aligned with StripDigestPersonalization in the Go service.
const sentences = /[^。！？!?\r\n]+[。！？!?]*|[。！？!?]+|[\r\n]+/gu;
const clauses = /[^，,；;]+[，,；;]*|[，,；;]+/gu;
const readerClause =
  /^(?:(?:根据|基于|结合|考虑到|符合|与|和|对照|关联|匹配|针对)?(?:你|您|读者)(?:(?:的|对|近期|最近|曾|此前|过去|平时).*(?:画像|兴趣|偏好|点赞|收藏|浏览|阅读记录|关注)|点赞|收藏|感兴趣)|(?:近期用户|读者近期)(?:点赞|收藏|关注)|本(?:条|文|新闻|则).*(?:兴趣|偏好|画像).*(?:相关|关系|关联|匹配|契合))/u;
const leadingConjunction = /^(?:但是|但|而且|且)\s*/u;

export function stripPersonalization(text?: string): string {
  return (text?.match(sentences) ?? []).map((sentence) => {
    const body = sentence.replace(/[。！？!?]+$/u, '');
    let removed = false;
    let gap = false;
    let kept = '';
    for (const clause of body.match(clauses) ?? []) {
      const candidate = clause.trim().replace(/^[>*\- ]+/u, '');
      if (readerClause.test(candidate)) {
        removed = true;
        gap = true;
        continue;
      }
      kept += gap ? clause.trim().replace(leadingConjunction, '') : clause;
      gap = false;
    }
    if (!removed) return sentence;
    kept = kept.trim().replace(/[，,；;]+$/u, '');
    return kept ? kept + sentence.slice(body.length) : '';
  }).join('').trim();
}
