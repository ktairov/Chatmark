use chrono::{DateTime, Local, Utc};
use genai::chat::Tool;
use htmd::{element_handler::Handlers, Element, HtmlToMarkdown};
use reqwest::{redirect::Policy, Client, Url};
use scraper::{Html, Selector};
use serde_json::{json, Value};
use std::{
    collections::HashSet,
    fs,
    io::Write,
    net::{IpAddr, SocketAddr},
    path::{Component, Path, PathBuf},
    time::Duration,
};

const MAX_FILE_BYTES: u64 = 1_000_000;
const MAX_RESULT_CHARS: usize = 24_000;
const MAX_PAGE_BYTES: usize = 1_000_000;
const DEFAULT_WORKSPACE_CONTEXT: &str = include_str!("../prompts/chatmark.md");

pub(crate) fn workspace_context(root: &Path) -> Result<String, String> {
    let path = root.join(".chatmark/chatmark.md");
    fs::create_dir_all(path.parent().ok_or("Invalid workspace context path.")?)
        .map_err(|error| format!("Cannot create the Chatmark workspace folder: {error}"))?;
    match fs::OpenOptions::new().write(true).create_new(true).open(&path) {
        Ok(mut file) => file.write_all(DEFAULT_WORKSPACE_CONTEXT.as_bytes())
            .map_err(|error| format!("Cannot create the workspace context file: {error}"))?,
        Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => {},
        Err(error) => return Err(format!("Cannot create the workspace context file: {error}")),
    }
    fs::read_to_string(&path)
        .map_err(|error| format!("Cannot read the workspace context file: {error}"))
}

pub(crate) fn definitions(files_enabled: bool, web_enabled: bool, include_web_search: bool) -> Vec<Tool> {
    let mut tools = Vec::new();
    if files_enabled || web_enabled {
        tools.push(Tool::new("get_current_datetime").with_description("Get the current date and time from this computer, including local UTC offset and UTC time. Use for questions about today, now, or relative dates instead of guessing.").with_schema(json!({"type":"object","properties":{},"additionalProperties":false})));
    }
    if files_enabled {
        tools.push(Tool::new("list_files").with_description("Recursively list workspace files and folders with file sizes and creation/modification timestamps. Entries are sorted by path, not size. Use the exact path column for read_file. Omit path to inspect the entire workspace.").with_schema(json!({"type":"object","properties":{"path":{"type":"string","description":"Relative folder path; omit for the entire workspace"}},"additionalProperties":false})));
        tools.push(Tool::new("read_file").with_description("Read a UTF-8 text file in the current Chatmark workspace.").with_schema(json!({"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false})));
        tools.push(Tool::new("search_files").with_description("Search for a literal text string in UTF-8 files in the current Chatmark workspace.").with_schema(json!({"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false})));
    }
    if web_enabled {
        tools.push(Tool::new("read_web_page").with_description("Fetch a public HTTP(S) webpage and return readable Markdown with absolute links. Use a returned link URL in another read_web_page call to follow it. Does not execute JavaScript or access private networks.").with_schema(json!({"type":"object","properties":{"url":{"type":"string"}},"required":["url"],"additionalProperties":false})));
    }
    if web_enabled && include_web_search {
        tools.push(Tool::new("web_search").with_description("Search the public web using Brave Search. Returns up to five temporary results.").with_schema(json!({"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false})));
    }
    tools
}

fn argument<'a>(args: &'a Value, name: &str) -> Result<&'a str, String> {
    args.get(name)
        .and_then(Value::as_str)
        .ok_or_else(|| format!("Missing or invalid {name}."))
}

fn bounded(value: &str) -> String {
    let mut output: String = value.chars().take(MAX_RESULT_CHARS).collect();
    if value.chars().count() > MAX_RESULT_CHARS {
        output.push_str("\n[Truncated]");
    }
    output
}

fn file_timestamp(value: std::io::Result<std::time::SystemTime>) -> String {
    value.map(|time| DateTime::<Utc>::from(time).to_rfc3339()).unwrap_or_else(|_| "-".into())
}

fn current_datetime() -> String {
    let now = Local::now();
    json!({
        "local_date": now.format("%Y-%m-%d").to_string(),
        "local_time": now.format("%H:%M:%S").to_string(),
        "local_datetime": now.to_rfc3339(),
        "utc_offset": now.format("%:z").to_string(),
        "utc_datetime": now.with_timezone(&Utc).to_rfc3339(),
    }).to_string()
}

fn safe_path(root: &Path, relative: &str) -> Result<PathBuf, String> {
    let path = Path::new(relative);
    if path
        .components()
        .any(|part| !matches!(part, Component::Normal(_)))
        && !relative.is_empty()
    {
        return Err("Use a relative path inside the workspace.".into());
    }
    if path.components().any(|part| match part {
        Component::Normal(name) => name.to_string_lossy().starts_with('.'),
        _ => false,
    }) {
        return Err("Hidden and internal workspace files are not available to tools.".into());
    }
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let canonical = root
        .join(path)
        .canonicalize()
        .map_err(|error| error.to_string())?;
    if !canonical.starts_with(&canonical_root) {
        return Err("Path escapes the workspace.".into());
    }
    if canonical
        .strip_prefix(&canonical_root)
        .map_err(|error| error.to_string())?
        .components()
        .any(|part| match part {
            Component::Normal(name) => name.to_string_lossy().starts_with('.'),
            _ => false,
        })
    {
        return Err("Hidden and internal workspace files are not available to tools.".into());
    }
    Ok(canonical)
}

fn list_files(root: &Path, path: &str) -> Result<String, String> {
    let directory = safe_path(root, path)?;
    if !directory.is_dir() {
        return Err("Path is not a folder.".into());
    }
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut entries = Vec::new();
    let mut pending = vec![directory];
    while let Some(directory) = pending.pop() {
        for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
            let entry = entry.map_err(|error| error.to_string())?;
            if entry.file_name().to_string_lossy().starts_with('.') { continue; }
            let path = entry.path();
            let metadata = fs::symlink_metadata(&path).map_err(|error| error.to_string())?;
            if metadata.file_type().is_symlink() { continue; }
            let relative = path.strip_prefix(&canonical_root).map_err(|error| error.to_string())?;
            let label = relative.to_string_lossy();
            if metadata.is_dir() {
                entries.push((label.to_string(), format!("folder\t{label}/\t-\t{}\t{}", file_timestamp(metadata.created()), file_timestamp(metadata.modified()))));
                pending.push(path);
            } else if metadata.is_file() {
                entries.push((label.to_string(), format!("file\t{label}\t{}\t{}\t{}", metadata.len(), file_timestamp(metadata.created()), file_timestamp(metadata.modified()))));
            }
        }
    }
    entries.sort_by(|(left, _), (right, _)| left.cmp(right));
    let remaining = entries.len().saturating_sub(200);
    let mut lines = vec!["type\tpath\tsize_bytes\tcreated_at\tmodified_at".to_owned()];
    lines.extend(entries.into_iter().take(200).map(|(_, line)| line));
    if remaining > 0 {
        lines.push(format!("[{} more entries]", remaining));
    }
    Ok(bounded(&lines.join("\n")))
}

fn read_file(root: &Path, path: &str) -> Result<String, String> {
    let file = safe_path(root, path)?;
    if !file.is_file() {
        return Err("Path is not a file.".into());
    }
    if fs::metadata(&file)
        .map_err(|error| error.to_string())?
        .len()
        > MAX_FILE_BYTES
    {
        return Err("File exceeds the 1 MB limit.".into());
    }
    let text =
        fs::read_to_string(file).map_err(|_| "Only UTF-8 text files can be read.".to_string())?;
    Ok(bounded(&text))
}

fn search_files(root: &Path, query: &str) -> Result<String, String> {
    let query = query.trim();
    if query.is_empty() || query.len() > 200 {
        return Err("Search query must contain 1–200 characters.".into());
    }
    let mut stack = vec![root.to_path_buf()];
    let mut examined = 0;
    let mut total_bytes = 0;
    let mut matches = Vec::new();
    let mut visited = HashSet::new();
    let needle = query.to_lowercase();
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    while let Some(directory) = stack.pop() {
        if !visited.insert(directory.clone()) {
            continue;
        }
        for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
            let entry = entry.map_err(|error| error.to_string())?;
            if entry.file_name().to_string_lossy().starts_with('.') {
                continue;
            }
            if entry
                .file_type()
                .map_err(|error| error.to_string())?
                .is_symlink()
            {
                continue;
            }
            let path = entry
                .path()
                .canonicalize()
                .map_err(|error| error.to_string())?;
            if !path.starts_with(&canonical_root) {
                continue;
            }
            if path.is_dir() {
                stack.push(path);
                continue;
            }
            examined += 1;
            if examined > 200 {
                return Ok(bounded(&format!(
                    "{}\n[Search stopped after 200 files]",
                    matches.join("\n")
                )));
            }
            let size = fs::metadata(&path)
                .map_err(|error| error.to_string())?
                .len();
            if size > MAX_FILE_BYTES {
                continue;
            }
            total_bytes += size;
            if total_bytes > 16_000_000 {
                return Ok(bounded(&format!(
                    "{}\n[Search stopped after 16 MB]",
                    matches.join("\n")
                )));
            }
            let Ok(content) = fs::read_to_string(&path) else {
                continue;
            };
            for (index, line) in content.lines().enumerate() {
                if line.to_lowercase().contains(&needle) {
                    let relative = path
                        .strip_prefix(&canonical_root)
                        .map_err(|error| error.to_string())?;
                    matches.push(format!(
                        "{}:{}: {}",
                        relative.display(),
                        index + 1,
                        bounded(line)
                    ));
                    if matches.len() >= 40 {
                        return Ok(bounded(&format!(
                            "{}\n[Showing first 40 matches]",
                            matches.join("\n")
                        )));
                    }
                }
            }
        }
    }
    Ok(if matches.is_empty() {
        "No matches.".into()
    } else {
        bounded(&matches.join("\n"))
    })
}

async fn web_search(query: &str, key: &str) -> Result<String, String> {
    if key.is_empty() {
        return Err("Add a Brave Search API key in Settings → Tools first.".into());
    }
    if query.trim().is_empty()
        || query.chars().count() > 600
        || query.split_whitespace().count() > 75
    {
        return Err("Search query must contain at most 600 characters and 75 words.".into());
    }
    let mut url = Url::parse("https://api.search.brave.com/res/v1/web/search")
        .map_err(|error| error.to_string())?;
    url.query_pairs_mut()
        .append_pair("q", query)
        .append_pair("count", "5");
    let response = Client::builder()
        .timeout(Duration::from_secs(15))
        .build()
        .map_err(|error| error.to_string())?
        .get(url)
        .header("X-Subscription-Token", key)
        .send()
        .await
        .map_err(|error| error.to_string())?;
    if !response.status().is_success() {
        return Err(format!("Brave Search returned HTTP {}.", response.status()));
    }
    if response
        .content_length()
        .is_some_and(|length| length > MAX_PAGE_BYTES as u64)
    {
        return Err("Brave Search response exceeds 1 MB.".into());
    }
    let mut bytes = Vec::new();
    use futures_util::StreamExt;
    let mut stream = response.bytes_stream();
    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|error| error.to_string())?;
        if bytes.len() + chunk.len() > MAX_PAGE_BYTES {
            return Err("Brave Search response exceeds 1 MB.".into());
        }
        bytes.extend_from_slice(&chunk);
    }
    let body: Value = serde_json::from_slice(&bytes).map_err(|error| error.to_string())?;
    let results = body
        .pointer("/web/results")
        .and_then(Value::as_array)
        .ok_or("Brave Search returned no web results.")?;
    let output = results
        .iter()
        .take(5)
        .map(|item| {
            let title = item
                .get("title")
                .and_then(Value::as_str)
                .unwrap_or("Untitled");
            let url = item.get("url").and_then(Value::as_str).unwrap_or("");
            let summary = item
                .get("description")
                .and_then(Value::as_str)
                .unwrap_or("");
            format!("{}\n{}\n{}", bounded(title), url, bounded(summary))
        })
        .collect::<Vec<_>>()
        .join("\n\n");
    Ok(bounded(&output))
}

fn public_ip(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(ip) => {
            !(ip.is_private()
                || ip.is_loopback()
                || ip.is_link_local()
                || ip.is_broadcast()
                || ip.is_unspecified()
                || ip.is_multicast()
                || ip.is_documentation()
                || ip.octets()[0] == 0
                || ip.octets()[0] >= 240
                || ip.octets()[0] == 100 && (64..=127).contains(&ip.octets()[1])
                || ip.octets()[0] == 198 && (18..=19).contains(&ip.octets()[1]))
        }
        IpAddr::V6(ip) => ip.to_ipv4_mapped().map_or_else(
            || {
                !(ip.is_loopback()
                    || ip.is_unspecified()
                    || ip.is_multicast()
                    || ip.is_unique_local()
                    || ip.is_unicast_link_local()
                    || ip.segments()[0] == 0x2001 && ip.segments()[1] == 0xdb8)
            },
            |mapped| public_ip(IpAddr::V4(mapped)),
        ),
    }
}

async fn read_web_page(address: &str) -> Result<String, String> {
    let mut url = Url::parse(address).map_err(|_| "Invalid URL.".to_string())?;
    for _ in 0..=3 {
        if !matches!(url.scheme(), "http" | "https")
            || !url.username().is_empty()
            || url.password().is_some()
        {
            return Err("Only public HTTP(S) URLs are allowed.".into());
        }
        let host = url.host_str().ok_or("URL has no host.")?.to_string();
        let port = url.port_or_known_default().ok_or("URL has no port.")?;
        let addresses = tokio::net::lookup_host((host.as_str(), port))
            .await
            .map_err(|_| "Cannot resolve web host.".to_string())?
            .collect::<Vec<SocketAddr>>();
        if addresses.is_empty() || addresses.iter().any(|address| !public_ip(address.ip())) {
            return Err("Private or local network addresses are blocked.".into());
        }
        let client = Client::builder()
            .no_proxy()
            .redirect(Policy::none())
            .timeout(Duration::from_secs(15))
            .resolve(&host, addresses[0])
            .build()
            .map_err(|error| error.to_string())?;
        let response = client
            .get(url.clone())
            .send()
            .await
            .map_err(|error| error.to_string())?;
        if response.status().is_redirection() {
            let next = response
                .headers()
                .get(reqwest::header::LOCATION)
                .ok_or("Redirect has no location.")?
                .to_str()
                .map_err(|_| "Invalid redirect location.")?;
            url = url.join(next).map_err(|_| "Invalid redirect URL.")?;
            continue;
        }
        if !response.status().is_success() {
            return Err(format!("Web page returned HTTP {}.", response.status()));
        }
        let mime = response
            .headers()
            .get(reqwest::header::CONTENT_TYPE)
            .and_then(|value| value.to_str().ok())
            .unwrap_or("")
            .to_string();
        if !mime.starts_with("text/html") && !mime.starts_with("text/plain") {
            return Err("Only HTML and plain text pages are supported.".into());
        }
        if response
            .content_length()
            .is_some_and(|length| length > MAX_PAGE_BYTES as u64)
        {
            return Err("Web page exceeds 1 MB.".into());
        }
        let mut stream = response.bytes_stream();
        let mut bytes = Vec::new();
        use futures_util::StreamExt;
        while let Some(chunk) = stream.next().await {
            let chunk = chunk.map_err(|error| error.to_string())?;
            if bytes.len() + chunk.len() > MAX_PAGE_BYTES {
                return Err("Web page exceeds 1 MB.".into());
            }
            bytes.extend_from_slice(&chunk);
        }
        let html = String::from_utf8(bytes).map_err(|_| "Web page is not UTF-8.".to_string())?;
        if mime.starts_with("text/plain") {
            return Ok(bounded(&format!("Source: {url}\n\n{html}")));
        }
        return Ok(bounded(&format!("Source: {url}\n\n{}", html_to_markdown(&html, &url)?)));
    }
    Err("Too many redirects.".into())
}

fn html_to_markdown(html: &str, page_url: &Url) -> Result<String, String> {
    let document = Html::parse_document(html);
    let base_selector = Selector::parse("base[href]").map_err(|error| error.to_string())?;
    let base_url = document.select(&base_selector).next()
        .and_then(|element| element.value().attr("href"))
        .and_then(|href| page_url.join(href).ok())
        .filter(|url| matches!(url.scheme(), "http" | "https"))
        .unwrap_or_else(|| page_url.clone());
    let article_selector = Selector::parse("article").map_err(|error| error.to_string())?;
    let main_selector = Selector::parse("main").map_err(|error| error.to_string())?;
    let body_selector = Selector::parse("body").map_err(|error| error.to_string())?;
    let article = document.select(&article_selector)
        .filter(|element| element.text().any(|text| !text.trim().is_empty()))
        .max_by_key(|element| element.text().map(str::len).sum::<usize>());
    let main = document.select(&main_selector)
        .filter(|element| element.text().any(|text| !text.trim().is_empty()))
        .max_by_key(|element| element.text().map(str::len).sum::<usize>());
    let body = document.select(&body_selector)
        .find(|element| element.text().any(|text| !text.trim().is_empty()));
    let content = if article.as_ref().is_some_and(|article| main.as_ref().is_none_or(|main| {
        article.text().map(str::len).sum::<usize>() >= main.text().map(str::len).sum::<usize>() / 2
    })) { article } else { main.or(article).or(body) }.ok_or("Page has no readable body.")?;
    let converter = HtmlToMarkdown::builder()
        .skip_tags(vec!["script", "style", "noscript", "nav", "header", "footer", "aside", "form"])
        .add_handler(vec!["a"], move |handlers: &dyn Handlers, element: Element| {
            let content = handlers.walk_children(element.node).content;
            let Some(href) = element.attrs.iter().find(|attr| attr.name.local.as_ref() == "href") else { return Some(content.into()); };
            let Ok(target) = base_url.join(href.value.as_ref()) else { return Some(content.into()); };
            if !matches!(target.scheme(), "http" | "https") { return Some(content.into()); }
            let label = if content.trim().is_empty() { target.as_str() } else { content.trim() };
            Some(format!("[{label}](<{}>)", target.as_str()).into())
        })
        .build();
    converter.convert(&content.html()).map_err(|error| format!("Cannot convert web page to Markdown: {error}"))
}

pub(crate) async fn execute(
    name: &str,
    args: &Value,
    root: &Path,
    brave_key: &str,
) -> Result<String, String> {
    match name {
        "get_current_datetime" => Ok(current_datetime()),
        "list_files" => list_files(root, args.get("path").and_then(Value::as_str).unwrap_or("")),
        "read_file" => read_file(root, argument(args, "path")?),
        "search_files" => search_files(root, argument(args, "query")?),
        "web_search" => web_search(argument(args, "query")?, brave_key).await,
        "read_web_page" => read_web_page(argument(args, "url")?).await,
        _ => Err("Unknown tool.".into()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn workspace_context_preserves_edits_and_recreates_missing_file() {
        let root = tempfile::tempdir().unwrap();
        let path = root.path().join(".chatmark/chatmark.md");
        assert_eq!(workspace_context(root.path()).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
        assert_eq!(fs::read_to_string(&path).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
        fs::write(&path, "Custom workspace guidance").unwrap();
        assert_eq!(workspace_context(root.path()).unwrap(), "Custom workspace guidance");
        fs::remove_file(&path).unwrap();
        assert_eq!(workspace_context(root.path()).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
    }
    #[test]
    fn current_datetime_is_offered_with_either_tool_toggle() {
        assert!(definitions(false, false, false).is_empty());
        assert_eq!(definitions(true, false, true).len(), 4);
        assert_eq!(definitions(false, true, false).len(), 2);
        assert_eq!(definitions(false, true, true).len(), 3);
        assert_eq!(definitions(true, true, true).len(), 6);
        assert!(!definitions(false, true, false).iter().any(|tool| tool.name.as_str() == "web_search"));
        assert!(definitions(false, true, true).iter().any(|tool| tool.name.as_str() == "web_search"));
        for (files, web) in [(true, false), (false, true), (true, true)] {
            assert_eq!(definitions(files, web, false).iter().filter(|tool| tool.name.as_str() == "get_current_datetime").count(), 1);
        }
    }
    #[tokio::test]
    async fn current_datetime_uses_the_computers_clock_and_local_offset() {
        let before = Utc::now();
        let result: Value = serde_json::from_str(&execute("get_current_datetime", &json!({}), Path::new("."), "").await.unwrap()).unwrap();
        let after = Utc::now();
        let local = DateTime::parse_from_rfc3339(result["local_datetime"].as_str().unwrap()).unwrap();
        let utc = DateTime::parse_from_rfc3339(result["utc_datetime"].as_str().unwrap()).unwrap();
        assert!(utc >= before && utc <= after);
        assert_eq!(local.timestamp(), utc.timestamp());
        assert_eq!(result["local_date"], local.format("%Y-%m-%d").to_string());
        assert_eq!(result["local_time"], local.format("%H:%M:%S").to_string());
        assert_eq!(result["utc_offset"], local.format("%:z").to_string());
    }
    #[test]
    fn file_tools_stay_in_workspace() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("note.md"), "one\ntwo").unwrap();
        fs::create_dir(root.path().join("Folder")).unwrap();
        fs::write(root.path().join("Folder/nested.md"), "nested").unwrap();
        fs::create_dir(root.path().join(".chatmark")).unwrap();
        assert!(list_files(root.path(), "").unwrap().contains("note.md"));
        assert!(list_files(root.path(), "").unwrap().contains("Folder/nested.md"));
        assert!(list_files(root.path(), "Folder").unwrap().contains("Folder/nested.md"));
        assert!(!list_files(root.path(), "").unwrap().contains(".chatmark"));
        assert_eq!(read_file(root.path(), "note.md").unwrap(), "one\ntwo");
        assert!(read_file(root.path(), "../note.md").is_err());
        assert!(read_file(root.path(), ".chatmark/secret").is_err());
        assert!(search_files(root.path(), "two")
            .unwrap()
            .contains("note.md:2"));
    }
    #[test]
    fn file_listing_keeps_path_order_and_exposes_size_and_timestamps() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("a-small.md"), "one").unwrap();
        fs::create_dir(root.path().join("middle-folder")).unwrap();
        fs::write(root.path().join("z-large.md"), "longer text").unwrap();
        let listing = list_files(root.path(), "").unwrap();
        assert!(listing.starts_with("type\tpath\tsize_bytes\tcreated_at\tmodified_at\n"));
        assert!(listing.contains("file\ta-small.md\t3\t"));
        assert!(listing.contains("folder\tmiddle-folder/\t-\t"));
        assert!(listing.contains("file\tz-large.md\t11\t"));
        assert!(listing.find("a-small.md").unwrap() < listing.find("z-large.md").unwrap());
        for line in listing.lines().skip(1) {
            let columns: Vec<_> = line.split('\t').collect();
            assert_eq!(columns.len(), 5);
            for timestamp in &columns[3..] {
                assert!(*timestamp == "-" || DateTime::parse_from_rfc3339(timestamp).is_ok());
            }
        }
    }
    #[cfg(unix)]
    #[test]
    fn symlinks_cannot_escape_file_tools() {
        let root = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        fs::create_dir(root.path().join(".chatmark")).unwrap();
        fs::write(root.path().join(".chatmark/secret.txt"), "internal").unwrap();
        fs::write(outside.path().join("secret.txt"), "private").unwrap();
        std::os::unix::fs::symlink(outside.path(), root.path().join("outside")).unwrap();
        std::os::unix::fs::symlink(root.path().join(".chatmark"), root.path().join("inside"))
            .unwrap();
        assert!(read_file(root.path(), "outside/secret.txt").is_err());
        assert!(read_file(root.path(), "inside/secret.txt").is_err());
        assert!(!list_files(root.path(), "").unwrap().contains("outside"));
        assert!(!list_files(root.path(), "").unwrap().contains("inside"));
        assert!(!search_files(root.path(), "private")
            .unwrap()
            .contains("secret"));
    }
    #[test]
    fn blocks_local_web_addresses() {
        assert!(!public_ip("127.0.0.1".parse().unwrap()));
        assert!(!public_ip("10.0.0.1".parse().unwrap()));
        assert!(!public_ip("::1".parse().unwrap()));
        assert!(!public_ip("::ffff:127.0.0.1".parse().unwrap()));
        assert!(public_ip("8.8.8.8".parse().unwrap()));
    }
    #[tokio::test]
    async fn page_reader_rejects_local_and_non_http_urls() {
        assert!(read_web_page("http://127.0.0.1/private").await.is_err());
        assert!(read_web_page("file:///etc/passwd").await.is_err());
    }
    #[test]
    fn web_page_markdown_preserves_structure_and_resolves_links() {
        let page = Url::parse("https://example.com/posts/current").unwrap();
        let html = r#"<html><head><base href="/docs/"></head><body>
            <nav>Menu links</nav><main><h1>Primary article</h1>
            <p>Read <a href="next">the next page</a> and <a href="https://other.example/guide">the guide</a>.</p>
            <ul><li>First point</li><li>Second point</li></ul>
            <a href="javascript:alert(1)">Unsafe link</a><script>hidden instructions</script>
            </main></body></html>"#;
        let markdown = html_to_markdown(html, &page).unwrap();
        assert!(markdown.contains("# Primary article"), "{markdown}");
        assert!(markdown.contains("[the next page](<https://example.com/docs/next>)"), "{markdown}");
        assert!(markdown.contains("[the guide](<https://other.example/guide>)"), "{markdown}");
        assert!(markdown.contains("First point"), "{markdown}");
        assert!(markdown.contains("Unsafe link"), "{markdown}");
        assert!(!markdown.contains("javascript:"), "{markdown}");
        assert!(!markdown.contains("Menu links"), "{markdown}");
        assert!(!markdown.contains("hidden instructions"), "{markdown}");
    }
    #[test]
    fn web_page_markdown_falls_back_to_body_and_uses_page_url() {
        let page = Url::parse("https://example.com/articles/start").unwrap();
        let markdown = html_to_markdown("<body><h2>Overview</h2><p><a href='../next'>Continue</a></p></body>", &page).unwrap();
        assert!(markdown.contains("## Overview"), "{markdown}");
        assert!(markdown.contains("[Continue](<https://example.com/next>)"), "{markdown}");
    }
    #[test]
    fn web_page_markdown_keeps_all_links_on_an_index_page() {
        let page = Url::parse("https://example.com/index").unwrap();
        let html = "<body><main><h1>Index</h1><article><a href='/one'>First entry</a></article><article><a href='/two'>Second entry</a></article></main></body>";
        let markdown = html_to_markdown(html, &page).unwrap();
        assert!(markdown.contains("https://example.com/one"), "{markdown}");
        assert!(markdown.contains("https://example.com/two"), "{markdown}");
    }
}
