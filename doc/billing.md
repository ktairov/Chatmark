# Recorded response cost

Chatmark stores the USD charge reported by OpenRouter as `usage.cost` in the message's `cost` metadata. It adds reported charges across model requests within a reply, including tool rounds. Repeated usage events for one request replace the earlier value.

The conversation header shows the sum of known charges from saved messages. Hidden messages still contribute. Scheduled Tasks also show the cost of a saved response when available. Amounts are displayed to three decimal places, while Markdown retains the saved numeric value.

For a successful reply, a missing or invalid charge leaves the complete cost unknown. A failed or stopped reply can retain the subtotal the provider reported before it stopped. A successful **Continue** adds to the prior charge if both charges are known. A reported zero is distinct from a missing charge.

This accounting covers saved model responses. Provider balances, subscription usage, and separately billed tools are tracked by the respective service. [OpenRouter usage accounting](https://openrouter.ai/docs/cookbook/administration/usage-accounting)
