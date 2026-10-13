//! Shared lexical ranking for request-local web and workspace retrieval.
use std::collections::{HashMap, HashSet};

pub(crate) fn words(text: &str) -> impl Iterator<Item = String> + '_ {
    text.split(|character: char| !character.is_alphanumeric())
        .filter(|word| !word.is_empty()).map(str::to_lowercase)
}

pub(crate) fn rank(texts: &[&str], terms: &HashSet<String>) -> Vec<(usize, f64)> {
    let mut frequencies = vec![];
    let mut lengths = vec![];
    let mut document_counts: HashMap<String, usize> = HashMap::new();
    for text in texts {
        let mut frequency: HashMap<String, usize> = HashMap::new();
        let mut length = 0;
        for word in words(text) {
            length += 1;
            if terms.contains(&word) { *frequency.entry(word).or_default() += 1; }
        }
        for term in frequency.keys() { *document_counts.entry(term.clone()).or_default() += 1; }
        frequencies.push(frequency); lengths.push(length);
    }
    let average_length = (lengths.iter().sum::<usize>() as f64 / texts.len().max(1) as f64).max(1.0);
    let mut ranked: Vec<_> = frequencies.iter().enumerate().filter_map(|(index, frequency)| {
        let mut score = 0.0;
        for (term, count) in frequency {
            let df = document_counts[term] as f64;
            let idf = (1.0 + (texts.len() as f64 - df + 0.5) / (df + 0.5)).ln();
            let tf = *count as f64;
            score += idf * tf * 2.2 / (tf + 1.2 * (0.25 + 0.75 * lengths[index] as f64 / average_length));
        }
        (score > 0.0).then_some((index, score))
    }).collect();
    ranked.sort_by(|a, b| b.1.total_cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
    ranked
}
