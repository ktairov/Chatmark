use super::stream::CompletionResult;
use crate::{
    conversations::{save_loaded, Conversation},
    crypto::UnlockedChats,
};
use std::path::Path;

pub(super) fn save_completion(
    root: &Path,
    conversation: &mut Conversation,
    message_index: usize,
    completion: &CompletionResult,
    unlocks: &UnlockedChats,
) -> Result<&'static str, String> {
    let message = conversation
        .messages
        .get_mut(message_index)
        .ok_or("Streaming response disappeared from the conversation.")?;
    message.input_tokens = completion.input_tokens;
    message.output_tokens = completion.output_tokens;
    message.tokens_per_second = completion.tokens_per_second;
    message.cost = completion.cost;
    message.error = completion.failure.clone();
    message.interrupted = completion.interrupted;
    conversation.meta.updated_at = chrono::Utc::now().to_rfc3339();
    save_loaded(root, conversation, unlocks)?;
    Ok(if completion.failure.is_some() {
        "failed"
    } else if completion.interrupted {
        "stopped"
    } else {
        "completed"
    })
}

pub(super) fn save_failure(
    root: &Path,
    conversation: &mut Conversation,
    message_index: usize,
    error: &str,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let message = conversation
        .messages
        .get_mut(message_index)
        .ok_or("Streaming response disappeared from the conversation.")?;
    message.error = Some(error.into());
    message.cost = None;
    message.interrupted = true;
    conversation.meta.updated_at = chrono::Utc::now().to_rfc3339();
    save_loaded(root, conversation, unlocks)
}

pub(super) struct StreamDraft<'a> {
    pub(super) conversation: &'a mut Conversation,
    pub(super) message_index: usize,
    pub(super) prefix: String,
    pub(super) reasoning_prefix: String,
}

impl StreamDraft<'_> {
    // Keep all streamed output in memory, including partial text on error paths.
    // Only save_completion/save_failure persist the conversation at termination.
    pub(super) fn update(
        &mut self,
        generated: &str,
        reasoning: &str,
        interrupted: bool,
    ) -> Result<(), String> {
        let message = self
            .conversation
            .messages
            .get_mut(self.message_index)
            .ok_or("Streaming response disappeared from the conversation.")?;
        message.content = format!("{}{}", self.prefix, generated);
        message.reasoning = format!("{}{}", self.reasoning_prefix, reasoning);
        message.interrupted = interrupted;
        Ok(())
    }
}
