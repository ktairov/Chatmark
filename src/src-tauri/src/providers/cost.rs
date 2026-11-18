//! Capture reported usage and OpenRouter charges without retaining response text.
use genai::chat::ChatOptions;
use std::{collections::BTreeMap, sync::{Arc, Mutex}};

#[derive(Clone, Default)]
pub(super) struct StreamAccounting(Arc<Mutex<CostState>>);

#[derive(Default)]
struct CostState {
    requests: usize,
    turns: BTreeMap<u64, TurnAccounting>,
}

#[derive(Default)]
struct TurnAccounting {
    cost: Option<f64>,
    input_tokens: Option<u64>,
    output_tokens: Option<u64>,
}

impl StreamAccounting {
    pub(super) fn begin_request(&self) {
        if let Ok(mut state) = self.0.lock() { state.requests += 1; }
    }

    pub(super) fn track(&self, options: ChatOptions) -> ChatOptions {
        let costs = self.clone();
        options.with_raw_frame_fn(move |context, frame| {
            let frame_json=frame.json();
            let usage = frame_json.as_ref().and_then(|value|value.pointer("/usage").or_else(||value.pointer("/response/usage")));
            if let Ok(mut state) = costs.0.lock() {
                let turn = state.turns.entry(context.stream_id).or_default();
                if let Some(usage) = usage {
                    if let Some(cost) = usage.get("cost").and_then(|value|value.as_f64()).filter(|cost|cost.is_finite() && *cost>=0.0) {turn.cost=Some(cost);}
                    turn.input_tokens=usage.get("prompt_tokens").or_else(||usage.get("input_tokens")).and_then(|value|value.as_u64()).or(turn.input_tokens);
                    turn.output_tokens=usage.get("completion_tokens").or_else(||usage.get("output_tokens")).and_then(|value|value.as_u64()).or(turn.output_tokens);
                }
            }
        })
    }

    pub(super) fn known_total(&self) -> Option<f64> {
        let state=self.0.lock().ok()?;
        let mut values=state.turns.values().filter_map(|turn|turn.cost).peekable();
        values.peek()?;
        values.try_fold(0.0, |sum,value|{let total=sum+value;total.is_finite().then_some(total)})
    }

    pub(super) fn reported_tokens(&self) -> (Option<u64>,Option<u64>) {
        let Ok(state)=self.0.lock() else {return (None,None);};
        let sum=|input|{
            let mut values=state.turns.values().filter_map(|turn|if input {turn.input_tokens} else {turn.output_tokens}).peekable();
            values.peek()?;
            values.try_fold(0_u64,|total,value|total.checked_add(value))
        };
        (sum(true),sum(false))
    }

    pub(super) fn total(&self) -> Option<f64> {
        let state = self.0.lock().ok()?;
        if state.turns.is_empty() || state.turns.len() != state.requests { return None; }
        state.turns.values().try_fold(0.0, |sum, cost| {
            let total = sum + cost.cost?;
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

pub(super) fn combined_reported_cost(previous: Option<f64>, next: Option<f64>) -> Option<f64> {
    match (previous,next) {
        (Some(previous),Some(next)) => combined_cost(Some(previous),Some(next)),
        (previous,next) => previous.or(next),
    }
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
        assert_eq!(combined_reported_cost(Some(0.002),None),Some(0.002));
        assert_eq!(combined_reported_cost(None,Some(0.0)),Some(0.0));
        assert_eq!(combined_reported_cost(None,None),None);
    }
}
