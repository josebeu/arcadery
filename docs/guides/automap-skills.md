# Walkthrough: Auto-map My Skills (Recommended)

Use **Auto-map my skills** to discover your project, global, and Arcadery `SKILL.md` files, assign them to workflow steps, and harden deterministic guardrails without touching any original skill file.

![Auto-map my skills walkthrough](../media/automap-skills.webp)

## Step 1: Open Auto-map from Overview or Step Config

Click **Auto-map my skills** (marked **Recommended**) from Overview's first-run card, Pan's Setup Wizard, or inside any step's **Step Configuration** dialog.

## Step 2: Review the Mandatory Screen-Movement Disclosure

Before opening any preview window or writing any config, Arcadery displays a plain-English disclosure explaining that:

- Pan will open a separate isolated Arcadery preview window.
- Your screen will move briefly while Pan tests, adjusts guardrails, and re-tests your mapped skills.
- You should avoid clicking inside the preview window while it runs.
- Your original `SKILL.md` files are never modified.

![Auto-map mandatory disclosure dialog](../media/automap-disclosure.png)

Click **Confirm** to begin, or **Cancel** to leave everything untouched.

## Step 3: Monitor Progress or Cancel Anytime

While Auto-map runs its bounded **5-pass** hardening loop (stopping early after **2 consecutive clean passes**), the dialog displays live progress (`Pass X/5: Auditing -> Adjusting -> Re-testing`) and a **Stop / Cancel** button that halts the loop immediately and rolls back uncommitted changes.

Once finished, click any step card in **Delivery** to inspect the mapped skills and experimental **Skill Audit** status.

![Mapped step configuration result](../media/step-config-modal.png)

## Next Steps

- Learn about every step setting in [Delivery & Step Configuration](../manual/delivery-and-steps.md).
- See how to review and acknowledge risk warnings in [Step Config, Skill Audit & Risk Warnings](step-config-and-risks.md).
