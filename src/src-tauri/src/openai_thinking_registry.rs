// The OpenAI Models API does not expose supported reasoning efforts. Keep this
// intentionally small: unknown model IDs use the provider default (Auto).
// Verify entries against the linked official model pages when updating them.
pub(crate) fn modes(model: &str) -> Option<&'static [&'static str]> {
    match model {
        // https://developers.openai.com/api/docs/models/gpt-5.4
        // https://developers.openai.com/api/docs/models/gpt-5.4-mini
        // https://developers.openai.com/api/docs/models/gpt-5.4-nano
        "gpt-5.4" | "gpt-5.4-mini" | "gpt-5.4-nano" =>
            Some(&["off", "low", "medium", "high", "xhigh"]),
        // https://developers.openai.com/api/docs/models/gpt-5.5
        "gpt-5.5" => Some(&["off", "low", "medium", "high", "xhigh"]),
        // https://developers.openai.com/api/docs/guides/deployment-checklist
        "gpt-6-astra" | "gpt-6.1-sol" =>
            Some(&["low", "medium", "high", "xhigh", "max"]),
        "gpt-6-sol" | "gpt-6-luna" =>
            Some(&["off", "low", "medium", "high", "xhigh", "max"]),
        // https://developers.openai.com/api/docs/models/gpt-4.1
        "gpt-4.1" => Some(&[]),
        _ => None,
    }
}

#[cfg(test)]
mod tests {
    use super::modes;

    #[test]
    fn registry_is_conservative_about_unknown_models() {
        assert_eq!(modes("gpt-5.4-nano"), Some(&["off", "low", "medium", "high", "xhigh"][..]));
        assert_eq!(modes("gpt-6-astra"), Some(&["low", "medium", "high", "xhigh", "max"][..]));
        assert_eq!(modes("gpt-4.1"), Some(&[][..]));
        assert_eq!(modes("gpt-5.4-nano-custom"), None);
    }
}
