---
name: review-checklist
description: The steps of a review, for a change of any size.
---

1. Count the changed lines with `scripts/count.sh`. Over 400, ask for smaller parts.
2. Look for each error that is dropped, and for each file that is opened and not closed.
3. Look for a test that fails without the change.
