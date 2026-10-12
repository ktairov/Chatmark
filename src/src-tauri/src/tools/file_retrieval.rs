use super::{bm25, web_retrieval};
use serde_json::{json, Value};
use std::collections::HashSet;

pub(super) struct Chunk {
    path: String,
    text: String,
    start_line: usize,
    end_line: usize,
    start_column: usize,
    pdf_pages: Option<usize>,
}

pub(super) fn append(output: &mut Vec<Chunk>, path: &str, text: &str, pdf_pages: Option<usize>) {
    let mut line = 1;
    let mut column = 1;
    for part in web_retrieval::chunks(text) {
        let start_line = line;
        let start_column = column;
        for character in part.text.chars() {
            if character == '\n' { line += 1; column = 1; } else { column += 1; }
        }
        output.push(Chunk { path:path.into(), text:part.text.into(), start_line, start_column,
            end_line:line - usize::from(part.text.ends_with('\n')), pdf_pages });
    }
}

pub(super) fn ranked(chunks: &[Chunk], terms: &HashSet<String>, offset: usize, limit: usize) -> (usize, usize, Vec<Value>) {
    let ranked = bm25::rank(&chunks.iter().map(|chunk|chunk.text.as_str()).collect::<Vec<_>>(), terms);
    let matched_files = ranked.iter().map(|(index,_)|chunks[*index].path.as_str()).collect::<HashSet<_>>().len();
    let matches = ranked.iter().skip(offset).take(limit).map(|(index, score)| {
        let chunk = &chunks[*index];
        let mut position = 0;
        for segment in chunk.text.split_inclusive(|character:char|!character.is_alphanumeric()) {
            if terms.contains(&segment.trim_matches(|character:char|!character.is_alphanumeric()).to_lowercase()) { break; }
            position += segment.chars().count();
        }
        let before: String = chunk.text.chars().take(position).collect();
        let line = chunk.start_line + before.chars().filter(|character|*character=='\n').count();
        let column = if let Some((_,tail)) = before.rsplit_once('\n') {tail.chars().count()+1} else {chunk.start_column+position};
        let snippet_start = position.saturating_sub(20);
        let mut snippet: String = chunk.text.chars().skip(snippet_start).take(240).collect();
        if snippet_start > 0 { snippet.insert(0, '…'); }
        if chunk.text.chars().count() > snippet_start + 240 { snippet.push('…'); }
        let start_line = line.saturating_sub(10).max(chunk.start_line);
        let end_line = chunk.end_line.min(start_line.saturating_add(99));
        let start_column = if start_line == chunk.start_line {chunk.start_column} else {1};
        let mut result = json!({"path":chunk.path,"line":line,"column":column,"start_line":start_line,"end_line":end_line,"start_column":start_column,"score":score,"snippet":snippet});
        if let Some(pages) = chunk.pdf_pages { result["format"]="pdf".into(); result["page_count"]=pages.into(); }
        result
    }).collect();
    (ranked.len(), matched_files, matches)
}
