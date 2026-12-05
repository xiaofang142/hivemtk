# Dedicated GCRA Redis fixture correction

Only the GCRA test helper changes: use the explicit test endpoint and authentication on DB15, avoid a default shared instance when configuration is absent, and treat configured connection failure as a failed test. Existing rate-limiter assertions, production logic and cache contracts are unchanged.

The external harness owns an ephemeral authenticated Redis and validates its container, label, run identity and port before each stage. It preserves the original credential scrub and native resource gate, adds only the owned Redis environment, and strengthens the child sandbox to block shared Redis ports. Separate launch receipts record the actual sandbox and wrapper hashes.

Verification, independent review and actual-master status are recorded in `test.md` and the external acceptance evidence. The module is not closed until actual-master regression is complete.
