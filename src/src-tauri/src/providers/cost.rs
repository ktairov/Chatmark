//! Capture OpenRouter's reported charge without retaining response text.
use genai::chat::ChatOptions;
use std::{collections::BTreeMap, sync::{Arc, Mutex}};

#[derive(Clone, Default)]
pub(super) struct OpenRouterCosts(Arc<Mutex<CostState>>);

#[derive(Default)]
struct CostState {
    requests: usize,
    turns: BTreeMap<u64, Option<f64>>,
}

impl OpenRouterCosts {
    pub(super) fn begin_request(&self) {
        if let Ok(mut state) = self.0.lock() { state.requests += 1; }
    }

    pub(super) fn track(&self, options: ChatOptions) -> ChatOptions {
        let costs = self.clone();
        options.with_raw_frame_fn(move |context, frame| {
            let reported = frame.json().and_then(|value| {
                value.pointer("/usage/cost").or_else(|| value.pointer("/response/usage/cost"))
                    .and_then(|value| value.as_f64()).filter(|value| value.is_finite() && *value >= 0.0)
            });
            if let Ok(mut state) = costs.0.lock() {
                let cost = state.turns.entry(context.stream_id).or_default();
                if reported.is_some() { *cost = reported; }
            }
        })
    }

    pub(super) fn total(&self) -> Option<f64> {
        let state = self.0.lock().ok()?;
        if state.turns.is_empty() || state.turns.len() != state.requests { return None; }
        state.turns.values().try_fold(0.0, |sum, cost| {
            let total = sum + (*cost)?;
            total.is_finite().then_some(total)
        })
    }
}

pub(super) fn combined_cost(previous: Option<f64>, next: Option<f64>) -> Option<f64> {
    previous.zip(next).and_then(|(previous, next)| {
        let total = previous + next;
        total.is_finite().then_some(total)
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn continuation_and_compaction_costs_keep_unknown_totals_unknown() {
        assert_eq!(combined_cost(Some(0.001), Some(0.002)), Some(0.003));
        assert_eq!(combined_cost(None, Some(0.002)), None);
        assert_eq!(combined_cost(Some(0.001), None), None);
        assert_eq!(combined_cost(Some(0.0), Some(0.0)), Some(0.0));
    }
}
