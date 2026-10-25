use super::*;

#[tokio::test]
#[ignore = "requires a local Ollama model"]
async fn ollama_gpt_oss_tool_round_trip_smoke_test() {
    use tauri::Manager;
    let directory = tempfile::tempdir().unwrap();
    crate::conversations::ensure_layout(directory.path()).unwrap();
    fs::write(directory.path().join("tank.md"), "A conversation about T-34 tank design.").unwrap();
    fs::write(directory.path().join("investment.md"), "A conversation about Warren Buffett and investing.").unwrap();
    let app = tauri::test::mock_app();
    app.manage(WorkspaceState::new(directory.path().to_path_buf()));
    let conversation = crate::conversations::create_conversation(
        crate::conversations::NewConversation {
            title: Some("Tool test".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: String::new(), tags: vec![],
        }, app.state(),
    ).unwrap();
    let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
        "id":"ollama", "name":"Ollama", "kind":"ollama",
        "base_url":std::env::var("CHATMARK_SMOKE_OLLAMA_URL").unwrap_or_else(|_|"http://127.0.0.1:11434/v1".into()), "models":[], "headers":{},
        "thinking_modes":["auto"], "local":true
    })).unwrap();
    let (_sender, stop) = watch::channel(false);

let completion = stream_completion(
        &connection, &conversation,
        ChatRequest::from_messages(vec![
            ChatMessage::user("Find the conversation about Warren Buffett."),
            ChatMessage::assistant("I found a possible investment conversation."),
            ChatMessage::user("Now find the conversation about the T-34 tank and give its file name."),
        ]),
        &std::env::var("CHATMARK_SMOKE_MODEL").unwrap_or_else(|_|"gpt-oss:20b".into()),
        StreamEnvironment {
            execution: &ExecutionContext::headless(directory.path().join("runtime"), directory.path().join("cache")), event_id: "test", message_id: "test-message", stop,
            tools: Some(ToolAccess { root: directory.path(), brave_key: "", files_enabled: true, web_enabled: false }),
        }, None,
    ).await.unwrap();
    assert!(completion.content.contains("tank.md"), "{}", completion.content);
    assert!(!completion.content.contains("investment.md"), "{}", completion.content);
}


#[tokio::test]
#[ignore = "requires a local Ollama model"]
async fn ollama_gpt_oss_largest_files_smoke_test() {
    use tauri::Manager;
    let directory = tempfile::tempdir().unwrap();
    crate::conversations::ensure_layout(directory.path()).unwrap();
    fs::write(directory.path().join("largest.md"), format!("ALPHA_MARKER {}", "a".repeat(1024))).unwrap();
    fs::write(directory.path().join("second.md"), format!("BETA_MARKER {}", "b".repeat(800))).unwrap();
    fs::write(directory.path().join("small.md"), "SMALL_MARKER").unwrap();
    let app = tauri::test::mock_app();
    app.manage(WorkspaceState::new(directory.path().to_path_buf()));
    let conversation = crate::conversations::create_conversation(
        crate::conversations::NewConversation {
            title: Some("File sizes".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: String::new(), tags: vec![],
        }, app.state(),
    ).unwrap();
    let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
        "id":"ollama", "name":"Ollama", "kind":"ollama",
        "base_url":std::env::var("CHATMARK_SMOKE_OLLAMA_URL").unwrap_or_else(|_|"http://127.0.0.1:11434/v1".into()), "models":[], "headers":{},
        "thinking_modes":["auto"], "local":true
    })).unwrap();
    let (_sender, stop) = watch::channel(false);

let completion = stream_completion(
        &connection, &conversation,
        ChatRequest::from_user("List workspace files, identify the two largest by byte size, read both, and reply with only the first marker word from each file. Do not quote any other file content."),
        &std::env::var("CHATMARK_SMOKE_MODEL").unwrap_or_else(|_|"gpt-oss:20b".into()),
        StreamEnvironment {
            execution: &ExecutionContext::headless(directory.path().join("runtime"), directory.path().join("cache")), event_id: "test", message_id: "test-message", stop,
            tools: Some(ToolAccess { root: directory.path(), brave_key: "", files_enabled: true, web_enabled: false }),
        }, None,
    ).await.unwrap();
    assert!(completion.content.contains("ALPHA_MARKER"), "{}", completion.content);
    assert!(completion.content.contains("BETA_MARKER"), "{}", completion.content);
    assert!(!completion.content.contains("SMALL_MARKER"), "{}", completion.content);
}
