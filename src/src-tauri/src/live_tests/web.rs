use super::*;

#[tokio::test]
#[ignore = "Downloads a public PDF for an explicit network smoke test"]
async fn reads_public_pdf_through_the_web_tool() {
    let raw = read_web_page("https://www.w3.org/WAI/ER/tests/xhtml/testfiles/resources/pdf/dummy.pdf", 0, MAX_WEB_PAGE_CHARS, None).await.unwrap();
    let result: Value = serde_json::from_str(&raw).unwrap();
    assert_eq!(result["format"], "pdf"); assert_eq!(result["page_count"], 1);
    assert!(result["content"].as_str().unwrap().contains("Dummy PDF file"));
}


#[tokio::test]
#[ignore = "Requires a public web request."]
async fn reads_the_berkshire_shareholder_letters_index_with_its_declared_charset() {
    let raw = read_web_page("https://www.berkshirehathaway.com/letters/letters.html", 0, MAX_WEB_PAGE_CHARS, None).await.unwrap();
    let result: Value = serde_json::from_str(&raw).unwrap();
    let content = result["content"].as_str().unwrap();
    assert!(content.to_lowercase().contains("shareholder"));
    assert!(content.contains("https://www.berkshirehathaway.com/letters/"));
    assert!(!content.contains('\u{fffd}'));
}


#[tokio::test]
#[ignore = "Requires a public web request."]
async fn reads_the_1989_berkshire_letter_from_its_public_html_page() {
    let url = "https://www.berkshirehathaway.com/letters/1989.html";
    let mut offset = 0;
    let mut full_text = String::new();
    let mut pages = 0;
    loop {
        let result: Value = serde_json::from_str(&read_web_page(url, offset, MAX_WEB_PAGE_CHARS, None).await.unwrap()).unwrap();
        assert_eq!(result["offset"], offset);
        full_text.push_str(result["content"].as_str().unwrap());
        pages += 1;
        match result["next_offset"].as_u64() {
            Some(next) => offset = next as usize,
            None => {
                assert_eq!(full_text.chars().count(), result["total_chars"]);
                break;
            },
        }
        assert!(pages < 20, "The letter should finish within 20 pages.");
    }
    assert!(pages > 1);
    assert!(full_text.contains("To the Shareholders"));
}
