//! PDF text extraction feeds the same request-local retrieval as HTML pages.
use std::io::{self, Write};

const MAX_PAGES: usize = 2000;
const MAX_TEXT_BYTES: usize = 10_000_000;

#[derive(Debug)]
pub(super) struct PdfText {
    pub markdown: String,
    pub pages: usize,
}

struct BoundedText { bytes: Vec<u8>, remaining: usize }
impl Write for BoundedText {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        if bytes.len() > self.remaining { return Err(io::Error::other("PDF extracted text exceeds 10 MB.")); }
        self.bytes.extend_from_slice(bytes);
        self.remaining -= bytes.len();
        Ok(bytes.len())
    }
    fn flush(&mut self) -> io::Result<()> { Ok(()) }
}

pub(super) fn extract(bytes: &[u8]) -> Result<PdfText, String> {
    // Some malformed PDFs can panic inside font/content decoding. Keep a bad
    // public document from unwinding through the application tool pipeline.
    std::panic::catch_unwind(|| extract_inner(bytes))
        .unwrap_or_else(|_| Err("PDF decoding failed: the document is malformed or unsupported.".into()))
}

fn extract_inner(bytes: &[u8]) -> Result<PdfText, String> {
    let mut document = lopdf::Document::load_mem(bytes).map_err(|error| format!("Cannot parse PDF: {error}"))?;
    if document.is_encrypted() {
        document.decrypt("").map_err(|_| "This PDF is password-protected. Passwords are not supported by this tool.".to_string())?;
    }
    let pages = document.get_pages();
    if pages.is_empty() { return Err("PDF contains no pages.".into()); }
    if pages.len() > MAX_PAGES { return Err("PDF exceeds the 2000-page processing limit.".into()); }
    let mut markdown = String::new();
    let mut has_text = false;
    for number in pages.keys() {
        let mut text = BoundedText { bytes: vec![], remaining: MAX_TEXT_BYTES.saturating_sub(markdown.len()) };
        let mut output = pdf_extract::PlainTextOutput::new(&mut text as &mut dyn Write);
        pdf_extract::output_doc_page(&document, &mut output, *number)
            .map_err(|error| format!("Cannot extract PDF page {number}: {error}"))?;
        let text = String::from_utf8(text.bytes).map_err(|_| "PDF text decoding produced invalid UTF-8.".to_string())?;
        has_text |= !text.trim().is_empty();
        markdown.push_str(&format!("## Page {number}\n\n{}\n\n", text.trim()));
        if markdown.len() > MAX_TEXT_BYTES { return Err("PDF extracted text exceeds 10 MB.".into()); }
    }
    if !has_text { return Err("PDF has no extractable text. It may be a scan and require OCR, which is not supported.".into()); }
    Ok(PdfText { markdown, pages: pages.len() })
}

#[cfg(test)]
pub(super) fn fixture(pages: &[&str]) -> Vec<u8> {
    use lopdf::{dictionary, content::{Content, Operation}, Object, Stream};
    let mut document = lopdf::Document::with_version("1.5");
    let pages_id = document.new_object_id();
    let font_id = document.add_object(dictionary! {"Type"=>"Font", "Subtype"=>"Type1", "BaseFont"=>"Helvetica", "Encoding"=>"WinAnsiEncoding"});
    let resources = document.add_object(dictionary! {"Font"=>dictionary! {"F1"=>font_id}});
    let mut kids = vec![];
    for text in pages {
        let (encoded, _, _) = encoding_rs::WINDOWS_1252.encode(text);
        let content = Content { operations: vec![Operation::new("BT", vec![]), Operation::new("Tf", vec!["F1".into(), 12.into()]), Operation::new("Td", vec![50.into(), 700.into()]), Operation::new("Tj", vec![Object::string_literal(encoded.into_owned())]), Operation::new("ET", vec![])] }.encode().unwrap();
        let content_id = document.add_object(Stream::new(dictionary! {}, content));
        let page_id = document.add_object(dictionary! {"Type"=>"Page", "Parent"=>pages_id, "Contents"=>content_id, "Resources"=>resources, "MediaBox"=>vec![0.into(),0.into(),595.into(),842.into()]});
        kids.push(page_id.into());
    }
    document.objects.insert(pages_id, dictionary! {"Type"=>"Pages", "Kids"=>kids, "Count"=>pages.len() as i64}.into());
    let catalog = document.add_object(dictionary! {"Type"=>"Catalog", "Pages"=>pages_id});
    document.trailer.set("Root", catalog);
    let mut bytes = vec![]; document.save_to(&mut bytes).unwrap(); bytes
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn extracts_page_boundaries_and_non_ascii_text() {
        let pdf = extract(&fixture(&["First page", "Caf\u{e9} report"])).unwrap();
        assert_eq!(pdf.pages, 2);
        assert!(pdf.markdown.contains("## Page 1\n\nFirst page"));
        assert!(pdf.markdown.contains("## Page 2"));
        assert!(pdf.markdown.contains("Caf\u{e9} report"));
    }
    #[test]
    fn reports_malformed_and_image_only_documents_instead_of_empty_success() {
        assert!(extract(b"%PDF-invalid").unwrap_err().contains("Cannot parse PDF"));
        assert!(extract(&fixture(&[""])).unwrap_err().contains("OCR"));
    }
    #[test]
    fn bounds_extracted_output_even_when_source_is_small() {
        let mut writer = BoundedText { bytes: vec![], remaining: 3 };
        assert_eq!(writer.write(b"abc").unwrap(), 3);
        assert!(writer.write(b"d").is_err());
        assert_eq!(writer.bytes, b"abc");
    }
    #[test]
    fn rejects_documents_above_the_page_limit_before_extracting_text() {
        let bytes = fixture(&vec![""; MAX_PAGES + 1]);
        assert!(extract(&bytes).unwrap_err().contains("2000-page"));
    }
}
