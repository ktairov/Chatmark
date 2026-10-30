use regex::Regex;
use std::sync::OnceLock;

pub(super) enum RecoveryAction {
    Correct(usize),
    Finish,
    Fail,
}

#[derive(Default)]
pub(super) struct MarkupRecovery {
    corrections: usize,
    last_round: Option<usize>,
    finishing: bool,
}

impl MarkupRecovery {
    pub(super) fn attempted(&self) -> bool { self.corrections > 0 || self.finishing }

    pub(super) fn next(&mut self, rounds: usize, final_only: bool) -> RecoveryAction {
        if self.finishing { return RecoveryAction::Fail; }
        // An executed tool round permits a fresh correction, up to two per run.
        if !final_only && self.last_round != Some(rounds) && self.corrections < 2 {
            self.last_round = Some(rounds);
            self.corrections += 1;
            return RecoveryAction::Correct(self.corrections);
        }
        if rounds > 0 {
            self.finishing = true;
            RecoveryAction::Finish
        } else { RecoveryAction::Fail }
    }
}

pub(super) fn finish_after_markup(request: &mut genai::chat::ChatRequest) {
    super::tool_session::finish_from_tool_results(request);
    request.system.get_or_insert_with(String::new).push_str("\nFormatting recovery: discard unfinished narration and write one complete, self-contained final answer to the original task from the tool results already collected. Those results remain valid. Tool protocol printed as text was NOT executed. Do not promise more searches, repeat tool calls, print protocol markup, or mention this recovery instruction. Explicitly state what could not be verified; never invent missing facts.");
}

/// Locate leaked tool protocol in visible text, excluding Markdown code samples.
/// This is detection only: never execute tool arguments parsed from this markup.
pub(super) fn leaked_tool_markup(text: &str) -> Option<usize> {
    static MARKER: OnceLock<Regex> = OnceLock::new();
    let marker = MARKER.get_or_init(|| Regex::new(
        r"(?i)<\s*/?\s*[|｜]\s*DSML\s*[|｜]|<\s*/?\s*(?:tool_calls?|function_calls)\s*>|<\s*function\s*=",
    ).expect("Valid tool protocol marker regex"));
    let mut offset = 0;
    let mut fence: Option<(u8, usize)> = None;
    for line in text.split_inclusive('\n') {
        let trimmed = line.trim_start();
        let bytes = trimmed.as_bytes();
        let fence_length = bytes
            .first()
            .copied()
            .filter(|byte| matches!(byte, b'`' | b'~'))
            .map(|first| bytes.iter().take_while(|byte| **byte == first).count())
            .unwrap_or(0);
        if fence_length >= 3 {
            match fence {
                None => fence = Some((bytes[0], fence_length)),
                Some((character, length))
                    if bytes[0] == character
                        && fence_length >= length
                        && trimmed[fence_length..].trim().is_empty() =>
                {
                    fence = None
                }
                _ => {}
            }
        } else if fence.is_none() {
            for found in marker.find_iter(line) {
                if !inside_inline_code(&line[..found.start()]) {
                    return Some(offset + found.start());
                }
            }
        }
        offset += line.len();
    }
    None
}

fn inside_inline_code(prefix: &str) -> bool {
    let mut delimiter = None;
    let mut characters = prefix.bytes().peekable();
    while let Some(character) = characters.next() {
        if character != b'`' {
            continue;
        }
        let mut length = 1;
        while characters.peek() == Some(&b'`') {
            characters.next();
            length += 1;
        }
        if delimiter == Some(length) {
            delimiter = None;
        } else if delimiter.is_none() {
            delimiter = Some(length);
        }
    }
    delimiter.is_some()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detects_ascii_unicode_and_spaced_dsml_after_visible_text() {
        for markup in [
            "<|DSML|tool_calls>",
            "<｜DSML｜tool_calls>",
            "< | DSML | invoke name=\"read_web_page\">",
            "<tool_call>",
            "</tool_call>",
            "</tool_calls>",
            "</function_calls>",
            "<function_calls>",
            "<function=read_file>",
        ] {
            let text = format!("I will read the sources.\n{markup}");
            assert_eq!(
                leaked_tool_markup(&text),
                Some("I will read the sources.\n".len())
            );
        }
    }

    #[test]
    fn ignores_literal_code_samples_and_ordinary_html() {
        for text in [
            "The marker `<|DSML|tool_calls>` is not an answer.",
            "Use ``<tool_call>`` as an example.",
            "Use `</tool_call>` as a literal closing tag.",
            "```xml\n</tool_call>\n```",
            "```xml\n<|DSML|tool_calls>\n```",
            "~~~xml\n<function_calls>\n~~~",
            "<div>Visible HTML</div>",
            "Normal answer with a DSML explanation.",
        ] {
            assert_eq!(leaked_tool_markup(text), None, "{text}");
        }
        assert!(leaked_tool_markup("```xml\n<tool_call>\n```\nNow <|DSML|tool_calls>").is_some());
    }
}
