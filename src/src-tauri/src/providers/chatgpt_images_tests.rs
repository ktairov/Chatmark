use super::*;
use genai::chat::ChatMessage;

const PNG: &str =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";

#[test]
fn serializes_image_only_and_interleaved_image_messages_without_changing_text_history() {
    for mime in ["image/png", "image/jpeg", "image/webp", "image/gif"] {
        let request = ChatRequest::new(vec![ChatMessage::user(vec![
            ContentPart::from_binary_base64(mime, PNG, None),
        ])]);
        let body = request_body(&request, "model", "auto").unwrap();
        assert_eq!(body["input"][0]["role"], "user");
        assert_eq!(
            body["input"][0]["content"],
            json!([{"type":"input_image","image_url":format!("data:{mime};base64,{PNG}"),"detail":"auto"}])
        );
        assert_eq!(body["store"], false);
        assert_eq!(body["stream"], true);
    }
    let request = ChatRequest::new(vec![
        ChatMessage::system("Instruction"),
        ChatMessage::user(vec![
            ContentPart::from_text("First image"),
            ContentPart::from_binary_base64("image/png", PNG, None),
            ContentPart::from_text("Compare with this"),
            ContentPart::from_binary_base64("image/png", PNG, None),
        ]),
        ChatMessage::assistant("Earlier answer"),
        ChatMessage::user("Follow-up question"),
    ]);
    let body = request_body(&request, "model", "auto").unwrap();
    assert_eq!(
        body["input"][0],
        json!({"role":"developer","content":"Instruction"})
    );
    let content = body["input"][1]["content"].as_array().unwrap();
    assert_eq!(content.len(), 4);
    assert_eq!(
        content[0],
        json!({"type":"input_text","text":"First image"})
    );
    assert_eq!(content[1]["type"], "input_image");
    assert_eq!(
        content[2],
        json!({"type":"input_text","text":"Compare with this"})
    );
    assert_eq!(content[3]["type"], "input_image");
    assert_eq!(
        body["input"][2],
        json!({"role":"assistant","content":"Earlier answer"})
    );
    assert_eq!(
        body["input"][3],
        json!({"role":"user","content":"Follow-up question"})
    );
}

#[test]
fn rejects_invalid_images_non_image_binaries_and_remote_sources_without_leaking_payloads() {
    let invalid = [
        (
            ContentPart::from_binary_base64("image/svg+xml", PNG, None),
            "PNG, JPEG",
        ),
        (
            ContentPart::from_binary_base64("audio/wav", PNG, None),
            "PNG, JPEG",
        ),
        (
            ContentPart::from_binary_base64("image/png", "private-invalid-image", None),
            "invalid base64",
        ),
        (
            ContentPart::from_binary_base64("image/png", "", None),
            "empty",
        ),
        (
            ContentPart::from_binary_url("image/png", "https://private.example/image.png", None),
            "local copies",
        ),
    ];
    for (part, expected) in invalid {
        let request = ChatRequest::new(vec![ChatMessage::user(vec![part])]);
        let error = request_body(&request, "model", "auto").unwrap_err();
        assert!(error.contains(expected));
        assert!(!error.contains("private-invalid-image"));
        assert!(!error.contains("private.example"));
    }
    let request = ChatRequest::new(vec![ChatMessage::assistant(vec![
        ContentPart::from_binary_base64("image/png", PNG, None),
    ])]);
    assert!(request_body(&request, "model", "auto")
        .unwrap_err()
        .contains("user messages"));
    // Cover both the decoded boundary and the early encoded-size guard.
    for length in [10_000_001, 10_000_003] {
        let data = STANDARD.encode(vec![0; length]);
        let request = ChatRequest::new(vec![ChatMessage::user(vec![
            ContentPart::from_binary_base64("image/png", data, None),
        ])]);
        assert!(request_body(&request, "model", "auto")
            .unwrap_err()
            .contains("10 MB"));
    }
}

#[test]
fn copied_plaintext_and_encrypted_images_reach_the_chatgpt_request_as_original_bytes() {
    use crate::{conversations::*, crypto::UnlockedChats, state::WorkspaceState};
    use tauri::Manager;
    for encrypted in [false, true] {
        let directory = tempfile::tempdir().unwrap();
        ensure_layout(directory.path()).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        app.manage(UnlockedChats::default());
        let mut chat = create_conversation(
            NewConversation {
                title: Some("Image question".into()),
                parent_conversation_id: None,
                forked_from_message_id: None,
                default_provider: Some("chatgpt".into()),
                default_model: Some("model".into()),
                system_prompt: None,
                folder: String::new(),
                tags: vec![],
            },
            app.state(),
        )
        .unwrap();
        if encrypted {
            chat = crate::crypto::encrypt_conversation(
                chat.meta.id.clone(),
                "test password".into(),
                app.state(),
                app.state(),
            )
            .unwrap();
        }
        let image = crate::attachments::attach_image(
            chat.meta.id.clone(),
            PNG.into(),
            "image/png".into(),
            app.state(),
            app.state(),
        )
        .unwrap();
        chat.messages.push(
            serde_json::from_value(json!({
                "id":"question","role":"user","content":"What is in this picture?",
                "created_at":"2026-10-25T09:00:00Z","attachments":[image.clone()]
            }))
            .unwrap(),
        );
        crate::conversations::save_loaded(directory.path(), &chat, &app.state()).unwrap();
        let chat = load_conversation(chat.meta.id, app.state(), app.state()).unwrap();
        let request =
            super::super::request::chat_request(&chat, directory.path(), &app.state()).unwrap();
        let body = request_body(&request, "model", "auto").unwrap();
        let content = body["input"][0]["content"].as_array().unwrap();
        assert!(content[0]["text"]
            .as_str()
            .unwrap()
            .contains("What is in this picture?"));
        assert_eq!(
            content[1]["image_url"],
            format!("data:image/png;base64,{PNG}")
        );
        assert_eq!(content[1]["detail"], "auto");
        let stored = std::fs::read(directory.path().join(image.path)).unwrap();
        assert_eq!(stored == STANDARD.decode(PNG).unwrap(), !encrypted);
    }
}
