//! Request-local lexical retrieval for large Markdown pages; no database or persistent cache.
use reqwest::Url;
use serde_json::json;
use std::collections::{HashMap, HashSet};

const CHUNK_CHARS: usize = 2_000;
const MAX_HITS: usize = 5;

struct Chunk<'a> {
    text: &'a str,
    start: usize,
    end: usize,
    section: String,
}

fn words(text: &str) -> impl Iterator<Item = String> + '_ {
    text.split(|character: char| !character.is_alphanumeric())
        .filter(|word| !word.is_empty())
        .map(str::to_lowercase)
}

fn first_match_position(text: &str, terms: &HashSet<String>) -> usize {
    let mut position = 0;
    for segment in text.split_inclusive(|character: char| !character.is_alphanumeric()) {
        let word = segment
            .trim_matches(|character: char| !character.is_alphanumeric())
            .to_lowercase();
        if terms.contains(&word) {
            return position;
        }
        position += segment.chars().count();
    }
    0
}

fn chunks(markdown: &str) -> Vec<Chunk<'_>> {
    let mut output = vec![];
    let mut byte_start = 0;
    let mut char_start = 0;
    let mut section = String::new();
    while byte_start < markdown.len() {
        let remaining = &markdown[byte_start..];
        let mut byte_end = remaining
            .char_indices()
            .nth(CHUNK_CHARS)
            .map(|(offset, _)| offset)
            .unwrap_or(remaining.len());
        if byte_end < remaining.len() {
            let window = &remaining[..byte_end];
            let boundary = window
                .rfind("\n\n")
                .map(|offset| offset + 2)
                .filter(|offset| window[..*offset].chars().count() >= CHUNK_CHARS / 3)
                .or_else(|| {
                    window
                        .rfind(char::is_whitespace)
                        .map(|offset| offset + window[offset..].chars().next().unwrap().len_utf8())
                        .filter(|offset| *offset >= byte_end / 2)
                });
            if let Some(boundary) = boundary {
                byte_end = boundary;
            }
        }
        let text = &remaining[..byte_end];
        for line in text.lines() {
            let line = line.trim();
            let level = line
                .chars()
                .take_while(|character| *character == '#')
                .count();
            if (1..=6).contains(&level) && line.as_bytes().get(level) == Some(&b' ') {
                section = line[level + 1..].chars().take(200).collect();
            }
        }
        let char_end = char_start + text.chars().count();
        output.push(Chunk {
            text,
            start: char_start,
            end: char_end,
            section: section.clone(),
        });
        byte_start += byte_end;
        char_start = char_end;
    }
    output
}

pub(super) fn result(
    url: &Url,
    markdown: &str,
    query: &str,
    limit: usize,
) -> Result<String, String> {
    if query.chars().count() > 600 {
        return Err("Page query exceeds 600 characters.".into());
    }
    let terms: HashSet<String> = words(query).collect();
    if terms.is_empty() {
        return Err("Provide search words in query.".into());
    }
    if terms.len() > 64 {
        return Err("Page query exceeds 64 distinct search words.".into());
    }
    let parts = chunks(markdown);
    let total_chars = parts.last().map_or(0, |part| part.end);
    let mut frequencies = vec![];
    let mut lengths = vec![];
    let mut document_counts: HashMap<String, usize> = HashMap::new();
    for part in &parts {
        let mut frequency: HashMap<String, usize> = HashMap::new();
        let mut length = 0;
        for word in words(part.text) {
            length += 1;
            if terms.contains(&word) {
                *frequency.entry(word).or_default() += 1;
            }
        }
        for term in frequency.keys() {
            *document_counts.entry(term.clone()).or_default() += 1;
        }
        frequencies.push(frequency);
        lengths.push(length);
    }
    let average_length =
        (lengths.iter().sum::<usize>() as f64 / parts.len().max(1) as f64).max(1.0);
    let mut ranked: Vec<(usize, f64)> = frequencies
        .iter()
        .enumerate()
        .filter_map(|(index, frequency)| {
            let mut score = 0.0;
            for (term, count) in frequency {
                let df = document_counts[term] as f64;
                let idf = (1.0 + (parts.len() as f64 - df + 0.5) / (df + 0.5)).ln();
                let tf = *count as f64;
                score += idf * tf * 2.2
                    / (tf + 1.2 * (0.25 + 0.75 * lengths[index] as f64 / average_length));
            }
            if score > 0.0 {
                if words(&parts[index].section).any(|word| terms.contains(&word)) {
                    score *= 1.25;
                }
                Some((index, score))
            } else {
                None
            }
        })
        .collect();
    ranked.sort_by(|a, b| b.1.total_cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
    let matched_chunks = ranked.len();
    let mut budget = limit;
    loop {
        // Reserve room for relevant chunks before adding their immediate neighbors.
        let mut selected = HashSet::new();
        let mut used = 0;
        for (index, _) in ranked.iter().take(MAX_HITS) {
            let size = parts[*index].end - parts[*index].start;
            if used + size + 8 <= budget {
                selected.insert(*index);
                used += size + 8;
            }
        }
        let centers: Vec<usize> = ranked
            .iter()
            .take(MAX_HITS)
            .map(|(index, _)| *index)
            .filter(|index| selected.contains(index))
            .collect();
        for index in centers {
            for neighbor in [
                index.checked_sub(1),
                index.checked_add(1).filter(|next| *next < parts.len()),
            ]
            .into_iter()
            .flatten()
            {
                let size = parts[neighbor].end - parts[neighbor].start;
                if !selected.contains(&neighbor) && used + size + 8 <= budget {
                    selected.insert(neighbor);
                    used += size + 8;
                }
            }
        }
        // A small explicit limit still yields an excerpt from the best matching chunk.
        if selected.is_empty() && !ranked.is_empty() && budget > 0 {
            selected.insert(ranked[0].0);
        }
        let mut indices: Vec<usize> = selected.into_iter().collect();
        indices.sort_unstable();
        let mut content = String::new();
        let mut ranges = vec![];
        let mut remaining = budget;
        let mut previous_index = None;
        for &index in &indices {
            if remaining == 0 {
                break;
            }
            let part = &parts[index];
            let separator = if content.is_empty() || previous_index == index.checked_sub(1) {
                ""
            } else {
                "\n\n[…]\n\n"
            };
            let separator_size = separator.chars().count();
            if separator_size >= remaining {
                break;
            }
            let available = remaining - separator_size;
            let start = if part.end - part.start > available {
                first_match_position(part.text, &terms)
                    .saturating_sub(available / 3)
                    .min((part.end - part.start).saturating_sub(available))
            } else {
                0
            };
            let text: String = part.text.chars().skip(start).take(available).collect();
            let size = text.chars().count();
            content.push_str(separator);
            content.push_str(&text);
            remaining -= size + separator_size;
            ranges.push(json!({"start_char":part.start+start,"end_char":part.start+start+size,"section":part.section}));
            previous_index = Some(index);
        }
        let response = json!({"url":url.as_str(),"query":query,"selection_only":true,"retrieval":"bm25","total_chars":total_chars,"returned_chars":content.chars().count(),"matched_chunks":matched_chunks,"next_offset":null,"ranges":ranges,"content":content,"note":if matched_chunks==0 {"No matching words found. Try alternate terms or the page's language; this is lexical, not semantic search."} else {"Selected excerpts, not the entire page. Search again with another query to check other topics; offset reads remain available without query."}}).to_string();
        if response.chars().count() <= super::MAX_WEB_RESULT_CHARS {
            return Ok(response);
        }
        if budget == 0 {
            return Err("Web page metadata exceeds the output limit.".into());
        }
        budget = budget.saturating_sub(1024);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::Value;

    #[test]
    fn retrieves_late_evidence_with_neighbors_and_source_ranges() {
        let markdown = format!("{}\n\n# Measurements\n\nBefore measurement: laboratory conditions.\n\nProcessor benchmark score: 98765.\n\nAfter measurement: independent verification.\n\n{}", "General unrelated discussion.\n\n".repeat(3000), "Additional unrelated information.\n\n".repeat(3000));
        let value: Value = serde_json::from_str(
            &result(
                &Url::parse("https://example.com").unwrap(),
                &markdown,
                "processor benchmark",
                32000,
            )
            .unwrap(),
        )
        .unwrap();
        assert_eq!(value["retrieval"], "bm25");
        assert_eq!(value["selection_only"], true);
        let content = value["content"].as_str().unwrap();
        assert!(content.contains("98765"));
        assert!(content.contains("laboratory conditions"));
        assert!(content.contains("independent verification"));
        assert!(content.chars().count() <= 32000);
        assert!(value["ranges"]
            .as_array()
            .unwrap()
            .iter()
            .any(|range| range["start_char"].as_u64().unwrap() > 32000));
    }

    #[test]
    fn rare_query_terms_outrank_frequent_words_and_small_limits_keep_the_match() {
        let markdown = format!(
            "{}\n\n# Measurements\n\n{} raretarget benchmark result.",
            "Processor general information.\n\n".repeat(3000),
            "Processor additional text. ".repeat(40)
        );
        let value: Value = serde_json::from_str(
            &result(
                &Url::parse("https://example.com").unwrap(),
                &markdown,
                "processor raretarget",
                2000,
            )
            .unwrap(),
        )
        .unwrap();
        assert!(value["content"].as_str().unwrap().contains("raretarget"));
        let small: Value = serde_json::from_str(
            &result(
                &Url::parse("https://example.com").unwrap(),
                &markdown,
                "raretarget",
                100,
            )
            .unwrap(),
        )
        .unwrap();
        assert!(small["content"].as_str().unwrap().contains("raretarget"));
        assert!(small["content"].as_str().unwrap().chars().count() <= 100);
    }

    #[test]
    fn reports_no_matches_instead_of_returning_an_unrelated_prefix() {
        let raw = result(
            &Url::parse("https://example.com").unwrap(),
            &"Unrelated content. ".repeat(3000),
            "quantum",
            32000,
        )
        .unwrap();
        let value: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(value["matched_chunks"], 0);
        assert_eq!(value["content"], "");
        assert!(value["note"].as_str().unwrap().contains("No matching"));
    }

    #[test]
    fn selection_respects_unicode_and_serialized_result_budgets() {
        let markdown = format!(
            "{}\n\n## TARGET\n\n{}",
            "Unicode café — text.\n\n".repeat(3000),
            "Target \\\" details.\n".repeat(3000)
        );
        for limit in [1, 500, 32000] {
            let raw = result(
                &Url::parse("https://example.com").unwrap(),
                &markdown,
                "target",
                limit,
            )
            .unwrap();
            assert!(raw.chars().count() <= super::super::MAX_WEB_RESULT_CHARS);
            let value: Value = serde_json::from_str(&raw).unwrap();
            assert!(value["content"].as_str().unwrap().chars().count() <= limit);
            let characters: Vec<char> = markdown.chars().collect();
            for range in value["ranges"].as_array().unwrap() {
                assert!(range["end_char"].as_u64().unwrap() as usize <= characters.len());
            }
        }
        assert!(result(
            &Url::parse("https://example.com").unwrap(),
            &markdown,
            &"x".repeat(601),
            32000
        )
        .is_err());
    }
}
