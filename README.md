# School Money backend

### How to run?

```sh
cp config/config.example.yaml config/config.local.yaml
docker compose up --build
```

- API: http://localhost:8080
- Swagger UI: http://localhost:8080/swagger/index.html
- S3 (SeaweedFS): http://localhost:8333

### File storage

SeaweedFS starts with three buckets: `uploads` is private and its objects expire 15 minutes after they are written; `avatars` can be read by anyone, but only the backend can write to it; `invoices` is private, and its files are downloaded through temporary links signed by the backend. The backend's S3 credentials and the access rules are in `seaweedfs/s3.json`.

### Admin account

On startup the server makes sure the account from the `admin` section of `config/config.local.yaml` exists and has the `admin` role. The startup fails if that section is missing or incomplete. The password is only used when the account is first created; changing it in the config later has no effect. The account is found by its e-mail, so if the admin changes their e-mail in the profile, the next startup creates a second admin account with the e-mail from the config.

### Authentication

Login and signup set an `access_token` cookie (short-lived) and a `refresh_token` cookie. Protected endpoints such as `GET /user/me` return `401` when the access token is missing or expired; call `POST /auth/refresh` and retry.

### Profile

`PUT /user/me` changes the first name, last name and e-mail. The new e-mail takes effect at once, with no confirmation e-mail; if another account already uses it, the request returns `409`. The avatar has its own endpoints under `/user/me/avatar`.

`PUT /user/me/password` takes the current password and the new one. A new password has 8 to 72 characters and at most 72 bytes, which is bcrypt's limit and the same rule as at signup. A wrong current password returns `403`, not `401`, so the frontend doesn't mistake it for an expired token and refresh. Other sessions stay logged in after the change.

`PUT /user/me/external-account` saves the external account: the bank account outside SchoolMoney that external transfers from the wallet go to. It takes a Polish IBAN, with or without spaces, and stores it without them. An IBAN of a SchoolMoney account (bank code `99900000`) is rejected. The account can be replaced but not removed; `externalIban` in the user response is `null` until one is saved.

### Classes

`POST /classes` creates a class from a name, a school and `requiresApproval`, and makes the current user its treasurer. `requiresApproval` must be sent even when it is `false`; it decides whether a child that joins with the code still waits for the treasurer's approval.

Every class gets a 6-character access code that the treasurer passes to parents outside the app. Codes use digits and capital letters without the look-alikes `0`, `O`, `1`, `I` and `L`, are stored without a dash and returned as `K7P-3QX`. Only the treasurer sees `accessCode` and `accessCodeGeneratedAt`; for anyone else they are left out of the response. `POST /classes/{id}/access-code` gives the class a new code, and the old one stops working at once; a member who isn't the treasurer gets `403`.

`GET /classes` lists the classes of the current user and `GET /classes/{id}` returns one of them. A user belongs to the classes they are treasurer of and the classes their children are in; any other class returns `404`. `myChildren` has the user's own children with their `status`, and `childrenCount` counts only approved children.

An admin can block a class, and `isBlocked` is `true` until the block is lifted. Members don't see the reason. Everything in the class can still be read, including its fundraisers and reports, and the chat works as before, but nothing else in it can change: a new access code, a new fundraiser and the membership changes described below return `409` with `class is blocked`. Its open fundraisers are blocked too, as described in "Fundraisers". Blocking the treasurer doesn't block the class, only its open fundraisers.

### Class membership

`POST /classes/join` takes a child of the current user and an access code, in any case and with or without the dash. If the class requires approval, the child is `pending` until the treasurer decides; otherwise it is `active` at once. A child has at most one class or pending request, so joining again returns `409`. The class of a child is in the `class` field of the `/children` responses.

`GET /classes/{id}/join-requests` lists the pending children. The treasurer accepts one with `POST /classes/{id}/join-requests/{childId}/approve` and rejects one with `DELETE /classes/{id}/join-requests/{childId}`; a rejected child can ask again. Until a child is approved, its parents see the class in `GET /classes`, but `GET /classes/{id}` returns `404`.

`GET /classes/{id}/children` lists the approved children with their birth dates and their parents' e-mails, and everyone in the class can see it. `DELETE /classes/{id}/children/{childId}` takes a child out of the class. The treasurer can remove any child, a parent only their own, which also withdraws a pending request. Everything paid for a removed child in the open fundraisers of the class goes back to the wallets of whoever paid it, in the same transaction, as "Refund for …" transfers that show up in the payments of each fundraiser. A fundraiser that is blocked or has paid out money keeps the payments, and the payers get their share when it is closed.

A child that is in a class can't be deleted (`409`) until it is removed from the class. A child that has been paid for in a fundraiser can't be deleted at all, so the history of payments stays complete. Deleting a pending child deletes its request too.

While the class is blocked, joining it, approving or rejecting a request and removing a child return `409` with `class is blocked`, also when a parent removes their own child or withdraws its request. The children and the join requests can still be listed. When only a fundraiser of the class is blocked, children can still join and leave.

### Ledger

Money is kept in accounts (`internal/database/ledger`). Amounts are whole grosze stored as `int64`, and every account has a fictional Polish IBAN. An account doesn't know who owns it: a wallet or a fundraiser stores its account ID.

Money only moves through `Transfer`, `Deposit` and `Withdraw`, and every movement is saved as a row in `transfers`. `Transfer` moves money between two accounts. `Deposit` adds money to one account (a top-up) and `Withdraw` takes it out of one (an external transfer). A deposit's row has no source account and a withdrawal's has no destination. Every movement locks the accounts it touches and fails with `ErrInsufficientFunds` instead of overdrawing; the database also rejects negative balances. An account's balance always equals the money it received minus the money it sent.

To move money together with other writes, use the ledger inside your transaction: `db.Transaction(func(tx *gorm.DB) error { l := ledger.New(tx); ... })`. If the transaction rolls back, its transfers roll back too. A transfer that fails inside it is undone on its own (it runs in a savepoint), so the transaction can carry on.

### Wallet

Every user has a wallet, which is a ledger account whose ID is stored in `users.wallet_account_id`. The account is opened together with the user in one transaction, so a failed signup leaves no account behind. A user that was created before wallets existed gets the account the first time they call any `/wallet` endpoint. All amounts are whole grosze (`10000` is 100,00 zł).

`GET /wallet` returns the `iban` and the `balance`. `POST /wallet/top-up` takes an `amount` (1 to 10000000) and a `method` (`blik`, `card` or `transfer`) and adds the money at once, because payments are simulated. The transaction is titled "Wallet top-up" and the method (`BLIK`, `Card` or `Bank transfer`) is its `details`.

`POST /wallet/external-transfer` takes money out of the wallet to the external account saved in the profile. It takes an `amount` of at least 100 (1,00 zł) and an optional `title` of up to 140 characters; without a title it is "External transfer". It returns `409` when the user has no external account and `422` when the balance is too low. The money leaves the wallet at once, so it is no longer in the available `balance`, but the transaction stays `pending` until the end of the next business day in Poland (Saturdays and Sundays are skipped, public holidays are not) and is `completed` after that. Its `details` hold the external IBAN with the middle hidden, like `PL61 … 2874`.

`GET /wallet/transactions` lists the transactions of the wallet, newest first, with `limit` (1 to 100, default 20), `offset` and an optional `direction` (`in` or `out`) that keeps only incoming or outgoing money. Each item has its `kind` (`deposit`, `withdrawal` or `transfer`), a `direction` (`in` or `out`), a `status` (`pending` or `completed`), the `amount`, the `title`, the `details` (a second line, or `null`) and `createdAt`; `total` is the number of all transactions.

### Conversations

There are two kinds of conversations, kept in the same `conversations` and `messages` tables. A class has one class conversation, created on first use, and two users have at most one direct conversation. `unreadCount` is the number of messages from other participants after the last one the user marked as read.

The participants of a class conversation are the treasurer and the parents of children that joined the class (a child still waiting for approval does not count). Everyone else gets `404`, as for a class that does not exist. `GET /classes/{id}/conversation` returns the class, its treasurer, the number of parents and `unreadCount`. `GET` and `POST /classes/{id}/conversation/messages` list and send messages, `POST /classes/{id}/conversation/read` marks the conversation as read.

A contact is a user the current user may start a direct conversation with: a parent or treasurer can start one with the admins and with the treasurer and parents of their classes, an admin only with treasurers. `POST /conversations` takes a `userId` and returns the direct conversation with that user (`200` if it exists, `201` if it was just created, `403` if the user is not a contact). Both participants of an existing direct conversation can always write in it, so an admin can answer anyone who wrote to them. `GET /conversations/contacts?search=` lists the user's contacts, matched by name, class name or school, each with their `role` (`admin`, `treasurer` or `parent`) and the `className`, `school` and `childName` that apply. `GET /conversations?search=` lists the user's direct conversations, newest activity first, with the `otherParticipant`, the `lastMessage` and `unreadCount`. `GET /conversations/unread-count` is the total for the menu badge, direct and class conversations together.

`GET` and `POST /conversations/{id}/messages` and `POST /conversations/{id}/read` work like the class conversation ones, and a conversation the user does not take part in is `404`. A message is trimmed and must be 1 to 2000 characters. Messages come oldest first, 50 at most: without parameters they are the latest 50, `before=<message id>` loads the 50 before that message and `after=<message id>` the 50 after it, which is how a client catches up after its socket reconnects.

New messages and unread counts are pushed over WebSockets, one socket per conversation and kind. `GET /classes/{id}/conversation/messages/socket` and `GET /conversations/{id}/messages/socket` send each new message of the conversation, in the same shape as the message list. `GET /classes/{id}/conversation/unread-count/socket` and `GET /conversations/{id}/unread-count/socket` send the user's `{"unreadCount": n}` for the conversation: once when the socket opens, then after each message from someone else and each time the user marks the conversation as read, from any tab. Only participants can open a socket (`404` otherwise), and only from a page on `server.frontend_origin` (`403` otherwise). The client keeps a socket open by sending anything at least every 90 seconds; the server never pings and closes a socket that stays silent longer. A client that falls 32 events behind is disconnected and should reconnect and load what it missed with `after`. Events are passed between sockets in memory, so for now all sockets of a conversation must be served by the same backend instance.
### Fundraisers

A fundraiser belongs to a class and only its treasurer creates and edits it. `POST /fundraisers` takes the `classId`, a `goal` (what the money is for, up to 100 characters), a `description` (up to 1000 characters), a `startDate` and an `endDate` (`YYYY-MM-DD`, the end not before the start) and an `amountPerChild` in grosze. A member of the class who isn't the treasurer gets `403`, anyone else `404`, and in a blocked class the treasurer gets `409`. Every fundraiser gets its own ledger account with an IBAN, opened in the same transaction.

There is no financial target to set: every child owes `amountPerChild`, so `targetAmount` is `amountPerChild` times `childrenCount`, the number of `children` listed below, and changes when children join or leave. `collectedAmount` is the sum of all payments, withdrawals and refunds, `paidOutAmount` is what the treasurer paid out and has not returned, and `balance` is what is in the account now: the first minus the second, or zero once the fundraiser is closed.

`PUT /fundraisers/{id}` takes the same fields without `classId`, and every one of them can change. Raising `amountPerChild` lets the children who had paid pay the difference. Lowering it moves no money: a child who had paid more keeps that `paidAmount` and counts as `paid`, and what is not spent goes back to the payers when the fundraiser is closed. The logo has the same upload flow as avatars under `/fundraisers/{id}/logo` and is returned as `logoUrl`.

`GET /fundraisers` lists the fundraisers of the user's classes, newest first, and `GET /fundraisers/{id}` returns one of them with `children`: every approved child of the class, and every child that left the class but still has money in the fundraiser (`hasLeft`), with its `paidAmount` and `status`, which is `unpaid`, `partial` or `paid`. The treasurer and the parents of approved children see a fundraiser; for anyone else it is `404`.

`POST /fundraisers/{id}/payments` pays for an approved child of the class from the wallet of the current user, who can be any member of the class, so parents can pay for each other's children. It takes the `childId` and an `amount` in grosze. A child can be paid for in parts until `amountPerChild` is reached; an `amount` above what the child still has to pay is `409`, and one above what is in the wallet is `422`. In the wallet history the transfer is titled with the goal and has "Payment for …" and the child's name as details. The response has the `amount`, the child's `paidAmount` and `status`.

`GET /fundraisers/{id}/payments` lists who paid for which child, how much and when, newest first. Withdrawals, refunds and closing refunds are in the list too, with a negative `amount` and the person who got the money back as `paidBy`. Who paid is not stored with the payment but taken from its transfer: the wallet it came from, or for a negative `amount` the wallet it went to.

`POST /fundraisers/{id}/children/{childId}/withdraw` gives the current user back everything they still have paid for that child: their payments minus what was already given back to them. Only their own money comes back; what other parents paid for the same child stays. Their payments stay in the list, and the withdrawal is added to it; in the wallet history it is titled with the goal, with "Withdrawal for …" and the child's name as details. The response has the withdrawn (negative) `amount` and the child's `paidAmount` and `status` after it. It returns `409` when the user has nothing left to withdraw for the child, or while money is paid out.

`POST /fundraisers/{id}/payouts` moves money from the fundraiser's account to the treasurer's wallet and `POST /fundraisers/{id}/returns` moves it back. Only the treasurer can do either (`403` for a parent). Both take an `amount` in grosze and a `title` of up to 140 characters that says what the money is for; in the wallet history the transfer is titled with the goal and has the `title` as details. A payout above the `balance` is `422`. A return above `paidOutAmount` is `409`, so the account never holds more than the parents paid, and one above what is in the treasurer's wallet is `422`. `GET /fundraisers/{id}/payouts` lists both for everyone in the class, newest first; returns have a negative `amount`.

While `paidOutAmount` is above zero nobody gets money back: withdrawing is `409`, and the payments for a child that leaves the class stay in the fundraiser. Otherwise the first parent to withdraw would leave the whole cost to the others. Once the treasurer returns everything parents can withdraw again; if not, they get their share when the fundraiser is closed.

`POST /fundraisers/{id}/close` closes the fundraiser for good and returns it with `closedAt`, which is `null` while it is open. Only the treasurer can do it. In the same transaction everything left in the account goes back to the wallets of the payers, split in proportion to how much each of them paid for each child, rounded down to whole grosze, with the grosze left over given one each to the payers in the order they first paid; the transfers have "Closing refund for …" and the child's name as details. Closing refunds are in the payments list with `isClosingRefund`, but they don't count in `collectedAmount` or in the `paidAmount` and `status` of a child, which stay as they were. A closed fundraiser can still be read, but every change to it, its money or its logo returns `409`. Removing a child from the class refunds nothing from closed fundraisers. `childrenCount`, `targetAmount` and `children` still follow the class after closing.

`GET /fundraisers/{id}/closing-refunds/preview` shows the treasurer what closing now would give back, before they confirm it: for every payer and child the `paidAmount` and the refunded `amount`. It moves no money, leaves out payers who get nothing and is `409` once the fundraiser is closed or while it is blocked.

The treasurer adds invoices and receipts for what was bought, and everyone in the class can see and download them. Adding one takes three requests:

1. `POST /fundraisers/{id}/invoices/upload-url` takes the `contentType` (`application/pdf`, `image/jpeg` or `image/png`) and the `size` in bytes, up to 10 MiB, and returns an `uploadUrl` and an `uploadId`.
2. `PUT` the file to `uploadUrl` within 5 minutes, with the same content type.
3. `POST /fundraisers/{id}/invoices` takes the `uploadId`, a `description` of up to 140 characters, an `amount` in grosze and the `date` of the invoice (`YYYY-MM-DD`). It returns `409` if the file is not there: it was never uploaded, or it expired, which happens 15 minutes after the upload.

`GET /fundraisers/{id}/invoices` lists the invoices, last added first. `GET /fundraisers/{id}/invoices/{invoiceId}/download-url` returns a `downloadUrl` that works for 5 minutes, so ask for it when the user opens the file. No invoices can be added to a closed fundraiser (`409`), but the ones it has can still be downloaded.

An admin can block a fundraiser. `isBlocked` is `true` while an open fundraiser, its class or its treasurer is blocked; the response doesn't say which one or why. The fundraiser can still be read, with its payments, payouts, invoices and report, but every change returns `409` with `fundraiser is blocked`: editing it, its logo, payments, withdrawals, payouts, returns, adding invoices and closing. The preview of closing refunds is `409` too. When a child leaves the class while the fundraiser is blocked, what was paid for it is not refunded: it stays in the fundraiser, also after the block is lifted, and the payers get their share when the fundraiser is closed. A closed fundraiser is never blocked, so its `isBlocked` is always `false`.

Notes for the frontend, where Figma differs from this API:

- An invoice has no number. Where Figma 5.2, 5.3 and 5.9 show one as the title of an invoice, show the `description`.
- A payout is not linked to an invoice. Where Figma 5.2, 5.3 and 5.9 show an invoice number next to a payout, leave it out and show the `title`.
- Figma 5.6 shows an external account as the target of a payout. The money goes to the treasurer's wallet, and only an external transfer from there leaves the app.

### Reports

Each report downloads as a PDF attachment. The server generates it in memory on request and keeps no copy. Errors return JSON without an attachment. A missing or invalid session gives `401`, a blocked account gives `403`, and an unknown or inaccessible resource gives `404`. The system report is the exception: a user who isn't an admin gets `403`. A failure to read the data or generate the PDF gives `500`.

Class, child and system reports cover the current school year from 1 September at midnight in `Europe/Warsaw` through today. They include open fundraisers and those closed at or after that midnight, regardless of their planned dates. Figures include the full visible history of each selected fundraiser. In class and child reports, a note under the report details indicates when a visible operation predates September. The system report always has a note that its totals cover the whole history.

The class and fundraiser reports show the status of each fundraiser: active, closed or blocked, without the reason for the block.

**Class report**

`GET /classes/{id}/report` downloads a file such as `class-report-3B-2026-12-08.pdf`. The treasurer and parents of approved children can download it.

Total payments add up the collected amounts after withdrawals and refunds for children who left. Total payouts subtract returns. Subtracting total payouts and closing refunds from total payments gives the balance of the fundraiser accounts.

The report follows Figma 6.1 with these differences.

- Labels are in English. Names, goals and titles keep their original wording.
- Recent operations shows up to ten rows. Closing refunds for each fundraiser share one row before the ten most recent rows are selected.
- Payouts show the treasurer's title without an invoice number because payouts have no invoice link.
- The closing refunds card appears only when money went back to payers at closing.

**System report**

`GET /admin/report` downloads a file such as `system-report-2026-12-08.pdf`. Only admins can download it.

It has the number of users (without admins), classes and approved children, the total payments, payouts and balance of all classes, and a table of the classes ordered by school and name. Each class has its treasurer, its approved children, the number of its fundraisers from the period, the money they collected and the balance of their accounts. Classes without fundraisers are in the table too, and a blocked class carries the label “(blocked)”. Payments, payouts, refunds and balances are counted as in the class report, so the figures of a class match its own report. There is no list of operations.

**Fundraiser report**

`GET /fundraisers/{id}/report` downloads a file such as `fundraiser-report-Theatre-trip-2026-12-08.pdf`. Anyone who can open the fundraiser can download its entire history, even after the school year ends.

The reader’s own approved children come first. Both groups sort by last name, first name and child ID. Former children with a positive paid amount stay in the second group and carry the label “(left the class)”. The signed operations add up to the fundraiser account balance.

**Child report**

`GET /children/{id}/report` downloads a file such as `child-report-Jan-Nowak-2026-12-08.pdf`.

- Each linked parent sees every eligible fundraiser in the child’s currently approved class, plus eligible former fundraisers with a positive paid amount for this child. This view takes priority when the parent is also a treasurer. With no approved membership, the report shows “No class” and keeps qualifying history. A pending request alone adds no fundraisers.
- A treasurer who is not a linked parent sees only the class where the child is currently approved. Activity elsewhere cannot affect the totals, count or period note. Pending and former memberships alone grant no access.

Only the child’s own operations appear. Their signed sum equals total payments less closing refunds. After rejoining a class, each fundraiser and operation appears once, including earlier refunds.

**Paid, amount due and refunds**

Both detailed reports show every visible operation newest first, breaking ties by descending transfer ID. Each closing refund has its own row. Paid includes payments from all payers less withdrawals and ordinary refunds. A full ordinary refund removes the former contribution from the child report. A closing refund preserves the paid amount and payment status. For example, 40 zł paid and 40 zł returned at closing gives 40 zł paid, 40 zł in closing refunds and a net change of zero.

Amount due is the shortfall for each approved child in an open fundraiser, with a minimum of zero. The report shows “—” for a former child or a closed fundraiser and counts zero toward the total.

### Admin

The `/admin` endpoints need the `admin` role; any other user gets `403`.

`GET /admin/users` lists the registered parents and treasurers, newest first; admins are not in the list. `search` matches a part of the first name, last name or e-mail, `status` is `active` or `blocked`, and `limit` and `offset` page through the result, with `total` counting all matches. A user is a `treasurer` if they are the treasurer of any class and a `parent` otherwise. `classes` has the names of the classes they treasure and of the classes their children are approved in. `registeredAt` of users who signed up before it was recorded is the time of the migration.

`GET /admin/users/{id}` returns the details of a user: the same fields as in the list, `classes` with the classes they treasure or have an approved child in (`id`, `name`, `school`, `isTreasurer`), their `children` with the class each one is in and whether the child is `pending` or `active` there (`class` is `null` for a child without a class; birth dates are not included), and `blocks`, the whole history of their blocks, newest first. A block in the history has the reason and the admin who blocked the user, and once it is lifted also the date, the reason and the admin who lifted it. An admin or an unknown id returns `404`.

`POST /admin/users/{id}/block` and `POST /admin/users/{id}/unblock` take a required `reason` (up to 1000 characters) and return `204`. A blocked user is turned away at once: their requests, `POST /auth/login` and `POST /auth/refresh` all return `403` with `account is blocked`, and the cookies of a refresh are cleared. Login checks the password first, so the answer doesn't show whether an account is blocked to someone who doesn't know it. Blocking a blocked user or unblocking an active one returns `409`, and an admin can't be blocked (`403`). Every block is kept with its reason, who did it and when, and the reason of lifting it, so the history stays after an unblock; while a user is blocked, `block` in their list entry has the date and the reason.

`GET /admin/classes` lists all classes, newest first. `search` matches a part of the class name, the school, or the treasurer's name or e-mail, and `status` is `active` or `blocked`. Each class has its `treasurer`, `childrenCount` with the approved children, `activeFundraisersCount` with the fundraisers that are neither closed nor blocked, and `block` with the date and the reason while the class is blocked.

`GET /admin/fundraisers` lists all fundraisers, newest first. `search` matches a part of the goal or the class name, and `status` is one of:

- `closed`: the treasurer has closed the fundraiser. It stays `closed` even if its class or treasurer is blocked.
- `blocked`: the fundraiser is not closed, and it, its class or its treasurer is blocked.
- `open`: any other fundraiser.

`block` has the date and the reason of the fundraiser's own block only. With `status: "blocked"` and `block: null` the block is on the class or the treasurer: it has to be lifted there, and unblocking the fundraiser returns `409`. Lifting the block of a class or a treasurer doesn't lift the fundraiser's own block.

Both lists take `limit` and `offset` and return `total` like the list of users.

`POST /admin/classes/{id}/block`, `POST /admin/classes/{id}/unblock`, `POST /admin/fundraisers/{id}/block` and `POST /admin/fundraisers/{id}/unblock` take the same `reason` as for users and return `204`. An unknown id returns `404`. Blocking something that already has its own block, unblocking something that doesn't, and blocking a closed fundraiser return `409`. These blocks are also kept after they are lifted.

Blocking a class stops every change in it, as described in "Classes" and "Class membership". Blocking a fundraiser stops every change to it and its money, as described in "Fundraisers". Blocking a class or a treasurer does the same to all open fundraisers of the class, or of every class of the treasurer, until that block is lifted.

`GET /admin/report` downloads the financial report of all classes as a PDF. It is described in "Reports".

For the frontend: hide "Zablokuj" for a closed fundraiser, although Figma 8.3 shows it, and show "Odblokuj" only when `block` is set.

### Tests

```sh
go test ./...
```

Database tests start a `postgres:18` container with testcontainers, so Docker must be running. `go test -short ./...` skips them.
