//! Decode declared web encodings before HTML parsing or lexical retrieval.
use encoding_rs::{Encoding, UTF_16BE, UTF_16LE, UTF_8, WINDOWS_1252};
use scraper::{Html, Selector};

fn charset(content_type: &str) -> Option<&str> {
    content_type.split(';').skip(1).find_map(|parameter| {
        let (name, value) = parameter.split_once('=')?;
        name.trim()
            .eq_ignore_ascii_case("charset")
            .then(|| value.trim().trim_matches(['\'', '"']))
    })
}

fn declared_encoding(label: &str) -> Result<&'static Encoding, String> {
    Encoding::for_label_no_replacement(label.as_bytes()).ok_or_else(|| {
        format!(
            "Unsupported web page charset: {}.",
            label.chars().take(80).collect::<String>()
        )
    })
}

fn html_encoding(bytes: &[u8]) -> Result<Option<&'static Encoding>, String> {
    // Encoding declarations are ASCII; sniff only a bounded HTML prefix, not the whole page.
    let prefix = String::from_utf8_lossy(&bytes[..bytes.len().min(16_384)]);
    let document = Html::parse_document(&prefix);
    let selector = Selector::parse("meta").map_err(|error| error.to_string())?;
    for element in document.select(&selector) {
        let label = element.value().attr("charset").or_else(|| {
            if element
                .value()
                .attr("http-equiv")
                .is_some_and(|value| value.eq_ignore_ascii_case("content-type"))
            {
                element.value().attr("content").and_then(charset)
            } else {
                None
            }
        });
        if let Some(label) = label {
            let encoding = declared_encoding(label)?;
            // HTML meta declarations cannot switch an ASCII HTML document to UTF-16.
            return Ok(Some(if encoding == UTF_16LE || encoding == UTF_16BE {
                UTF_8
            } else {
                encoding
            }));
        }
    }
    Ok(None)
}

pub(super) fn decode(bytes: &[u8], content_type: &str, plain_text: bool) -> Result<String, String> {
    let encoding = if let Some((encoding, _)) = Encoding::for_bom(bytes) {
        encoding
    } else if let Some(label) = charset(content_type) {
        declared_encoding(label)?
    } else if !plain_text {
        html_encoding(bytes)?.unwrap_or_else(|| {
            if std::str::from_utf8(bytes).is_ok() {
                UTF_8
            } else {
                WINDOWS_1252
            }
        })
    } else {
        UTF_8
    };
    let (text, _, malformed) = encoding.decode(bytes);
    if malformed {
        return Err(format!(
            "Web page contains invalid {} sequences.",
            encoding.name()
        ));
    }
    Ok(text.into_owned())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn decodes_the_berkshire_word_html_meta_declaration() {
        let bytes = b"<html><head><meta http-equiv=Content-Type content=\"text/html; charset=windows-1252\"></head><body><p>Shareholders\x92 letters \x97 archive.</p></body></html>";
        let text = decode(bytes, "text/html", false).unwrap();
        assert!(text.contains("Shareholders\u{2019} letters \u{2014} archive."));
    }

    #[test]
    fn honors_the_http_charset_before_a_conflicting_html_declaration() {
        let text = decode(
            b"<meta charset=utf-8><p>Price \x80 100</p>",
            "Text/HTML; Charset=\"WINDOWS-1252\"",
            false,
        )
        .unwrap();
        assert!(text.contains("Price \u{20ac} 100"));
    }

    #[test]
    fn honors_bom_before_http_charset_and_removes_it() {
        assert_eq!(
            decode(
                &[0xff, 0xfe, b'A', 0, 0xa3, 0],
                "text/plain; charset=windows-1252",
                true
            )
            .unwrap(),
            "A\u{a3}"
        );
        assert_eq!(
            decode(b"\xef\xbb\xbfUTF-8 text", "text/plain", true).unwrap(),
            "UTF-8 text"
        );
    }

    #[test]
    fn decodes_modern_meta_and_other_declared_encodings() {
        let text = decode(
            b"<META CHARSET='windows-1251'><p>\xcf\xf0\xe8\xe2\xe5\xf2</p>",
            "text/html",
            false,
        )
        .unwrap();
        assert!(text.contains("\u{041f}\u{0440}\u{0438}\u{0432}\u{0435}\u{0442}"));
        assert_eq!(
            decode(b"caf\xe9", "text/plain; charset=iso-8859-1", true).unwrap(),
            "caf\u{e9}"
        );
    }

    #[test]
    fn preserves_undeclared_utf8_and_falls_back_only_for_html() {
        let text = "Unicode caf\u{e9} \u{2014} text";
        assert_eq!(decode(text.as_bytes(), "text/html", false).unwrap(), text);
        assert_eq!(
            decode(b"<p>Old \x93quoted\x94 text.</p>", "text/html", false).unwrap(),
            "<p>Old \u{201c}quoted\u{201d} text.</p>"
        );
        assert!(decode(b"Unknown \xff data", "text/plain", true).is_err());
    }

    #[test]
    fn rejects_unknown_labels_and_malformed_declared_utf8() {
        assert!(
            decode(b"Text", "text/plain; charset=unknown-encoding", true)
                .unwrap_err()
                .contains("Unsupported")
        );
        assert!(decode(
            b"<meta charset=unknown-encoding><p>Text</p>",
            "text/html",
            false
        )
        .is_err());
        assert!(
            decode(b"<meta charset=utf-8><p>\xff</p>", "text/html", false)
                .unwrap_err()
                .contains("invalid UTF-8")
        );
    }

    #[test]
    fn ignores_meta_lookalikes_in_comments_and_scripts() {
        let text = "<!-- <meta charset=unknown> --><script>const sample='<meta charset=unknown>';</script><p>UTF-8 caf\u{e9}</p>";
        assert_eq!(decode(text.as_bytes(), "text/html", false).unwrap(), text);
    }
}
