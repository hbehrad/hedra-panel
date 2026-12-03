# Integrated Telegram shop backend

The shop runs inside the existing Go `tgbot` receiver. It uses the existing
`tgBotToken`, `tgBotChatId`, proxy/API-server settings and long-polling loop;
there is no PHP component, second bot, or second bot token.

## Settings

Card-to-card configuration is stored in the existing `settings` table:

- `shopCardNumber` (default empty; card payments are unavailable until set)
- `shopCardHolder` (default empty)
- `shopCurrency` (default `Toman`; prices and wallets still use integer Toman)
- `shopPerGBPriceToman` (default `5000`; custom volume-only renewals use GB × this price)
- `shopMinCustomGB` (default `1`; minimum custom volume in GB)

Administrators manage these through `GET`/`POST /panel/api/shop/config`.
Telegram token/admin settings are not duplicated in the shop API.

## Panel API

All routes require the normal panel API authentication and `requireAdmin`, and
return the panel `Msg` envelope (`success`, `msg`, `obj`).

- `GET|POST /panel/api/shop/config`
- `GET|POST /panel/api/shop/plans`
- `POST /panel/api/shop/plans/delete/:id`
- `GET /panel/api/shop/orders` (newest first)
- `GET /panel/api/shop/users`
- `POST /panel/api/shop/users/balance` with
  `{ "telegramId": 123, "amountToman": 50000 }`; the amount is a signed,
  non-zero delta and an overdraft is rejected.

A plan's `trafficBytes` is bytes (not GB), `priceToman` is an integer, and
`groupId` selects the existing inbound group used for new-client fan-out.
Reseller create/update actions additionally accept `telegramId` and
`discountPercent` (0 through 100). A discount is resolved only by an exact,
enabled reseller/Telegram buyer ID match.

## Order transitions

Wallet orders debit and enter `processing` atomically, then one worker claims
`fulfilling`. Card orders move from `awaiting_receipt` to `pending_review` when
the buyer submits a receipt; an admin approval performs the same single claim.
Successful delivery ends at `completed`, rejection at `rejected`, and failed
fulfillment at `failed`. A failed wallet fulfillment refunds its snapshotted
amount in the same transaction that closes the claim. Repeated callbacks only
read the resulting state and cannot deliver or refund again.

External client/node writes are intentionally delegated to the existing client
services. As with other panel client fan-out operations, those external writes
are not one distributed database transaction; the order error and wallet refund
are recorded if any step reports failure.

## Wallet top-ups

The wallet screen includes an **Add balance** action. The customer enters a
positive Toman amount, receives the configured card details, and submits a
receipt. This creates a `topup` order with no plan or client. Admin approval
credits that amount exactly once; repeated approval cannot credit again.
Rejection does not change the wallet balance.

## Custom volume renewals

Old Telegram-linked clients can choose **Add volume**, enter a positive GB
amount, and see the exact quote before paying. The amount is `GB ×
shopPerGBPriceToman`, with the direct reseller discount applied when eligible.
Every custom volume purchase starts a fresh **30-day validity window**, even
for expired or depleted services. Active limited clients keep usage and gain
volume; expired/depleted clients receive a fresh quota window and are
re-enabled only when their disable was lifecycle-related. Unlimited expiry or
quota must be changed by an administrator first.
