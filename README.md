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

SeaweedFS starts with two buckets: `uploads` is private and its objects expire 15 minutes after they are written; `avatars` can be read by anyone, but only the backend can write to it. The backend's S3 credentials and the access rules are in `seaweedfs/s3.json`.

### Admin account

On startup the server makes sure the account from the `admin` section of `config/config.local.yaml` exists and has the `admin` role. The startup fails if that section is missing or incomplete. The password is only used when the account is first created; changing it in the config later has no effect. The account is found by its e-mail, so if the admin changes their e-mail in the profile, the next startup creates a second admin account with the e-mail from the config.

### Authentication

Login and signup set an `access_token` cookie (short-lived) and a `refresh_token` cookie. Protected endpoints such as `GET /user/me` return `401` when the access token is missing or expired; call `POST /auth/refresh` and retry.

### Profile

`PUT /user/me` changes the first name, last name and e-mail. The new e-mail takes effect at once, with no confirmation e-mail; if another account already uses it, the request returns `409`. The avatar has its own endpoints under `/user/me/avatar`.

`PUT /user/me/password` takes the current password and the new one. A new password has 8 to 72 characters and at most 72 bytes, which is bcrypt's limit and the same rule as at signup. A wrong current password returns `403`, not `401`, so the frontend doesn't mistake it for an expired token and refresh. Other sessions stay logged in after the change.

`PUT /user/me/payout-account` saves the bank account that external transfers from the wallet go to. It takes a Polish IBAN, with or without spaces, and stores it without them. An IBAN of a SchoolMoney account (bank code `99900000`) is rejected. The account can be replaced but not removed; `payoutIban` in the user response is `null` until one is saved.

### Classes

`POST /classes` creates a class from a name, a school and `requiresApproval`, and makes the current user its treasurer. `requiresApproval` must be sent even when it is `false`; it decides whether a child that joins with the code still waits for the treasurer's approval.

Every class gets a 6-character access code that the treasurer passes to parents outside the app. Codes use digits and capital letters without the look-alikes `0`, `O`, `1`, `I` and `L`, are stored without a dash and returned as `K7P-3QX`. Only the treasurer sees `accessCode` and `accessCodeGeneratedAt`; for anyone else they are left out of the response. `POST /classes/{id}/access-code` gives the class a new code, and the old one stops working at once; a member who isn't the treasurer gets `403`.

`GET /classes` lists the classes of the current user and `GET /classes/{id}` returns one of them. A user belongs to the classes they are treasurer of and the classes their children are in; any other class returns `404`. `myChildren` has the user's own children with their `status`, and `childrenCount` counts only approved children.

### Class membership

`POST /classes/join` takes a child of the current user and an access code, in any case and with or without the dash. If the class requires approval, the child is `pending` until the treasurer decides; otherwise it is `active` at once. A child has at most one class or pending request, so joining again returns `409`. The class of a child is in the `class` field of the `/children` responses.

`GET /classes/{id}/join-requests` lists the pending children. The treasurer accepts one with `POST /classes/{id}/join-requests/{childId}/approve` and rejects one with `DELETE /classes/{id}/join-requests/{childId}`; a rejected child can ask again. Until a child is approved, its parents see the class in `GET /classes`, but `GET /classes/{id}` returns `404`.

`GET /classes/{id}/children` lists the approved children with their birth dates and their parents' e-mails, and everyone in the class can see it. `DELETE /classes/{id}/children/{childId}` takes a child out of the class. The treasurer can remove any child, a parent only their own, which also withdraws a pending request.

A child that is in a class can't be deleted (`409`) until it is removed from the class. Deleting a pending child deletes its request too.

### Ledger

Money is kept in accounts (`internal/database/ledger`). Amounts are whole grosze stored as `int64`, and every account has a fictional Polish IBAN. An account doesn't know who owns it: a wallet or a fundraiser stores its account ID.

Money only moves through `Transfer`, `Deposit` and `Withdraw`, and every movement is saved as a row in `transfers`. `Transfer` moves money between two accounts. `Deposit` adds money to one account (a top-up) and `Withdraw` takes it out of one (a payment or a payout). A deposit's row has no source account and a withdrawal's has no destination. Every movement locks the accounts it touches and fails with `ErrInsufficientFunds` instead of overdrawing; the database also rejects negative balances. An account's balance always equals the money it received minus the money it sent.

To move money together with other writes, use the ledger inside your transaction: `db.Transaction(func(tx *gorm.DB) error { l := ledger.New(tx); ... })`. If the transaction rolls back, its transfers roll back too. A transfer that fails inside it is undone on its own (it runs in a savepoint), so the transaction can carry on.

### Wallet

Every user has a wallet, which is a ledger account whose ID is stored in `users.wallet_account_id`. The account is opened together with the user in one transaction, so a failed signup leaves no account behind. A user that was created before wallets existed gets the account the first time they call any `/wallet` endpoint. All amounts are whole grosze (`10000` is 100,00 zł).

`GET /wallet` returns the `iban` and the `balance`. `POST /wallet/top-up` takes an `amount` (1 to 10000000) and a `method` (`blik`, `card` or `transfer`) and adds the money at once, because payments are simulated. The transaction is titled "Wallet top-up" and the method (`BLIK`, `Card` or `Bank transfer`) is its `details`.

`POST /wallet/external-transfer` takes money out of the wallet to the payout account saved in the profile. It takes an `amount` of at least 100 (1,00 zł) and an optional `title` of up to 140 characters; without a title it is "Withdrawal to bank account". It returns `409` when the user has no payout account and `422` when the balance is too low. The money leaves the wallet at once, so it is no longer in the available `balance`, but the transaction stays `pending` until the end of the next business day in Poland (Saturdays and Sundays are skipped, public holidays are not) and is `completed` after that. Its `details` hold the payout IBAN with the middle hidden, like `PL61 … 2874`.

`GET /wallet/transactions` lists the transactions of the wallet, newest first, with `limit` (1 to 100, default 20), `offset` and an optional `direction` (`in` or `out`) that keeps only incoming or outgoing money. Each item has its `kind` (`deposit`, `withdrawal` or `transfer`), a `direction` (`in` or `out`), a `status` (`pending` or `completed`), the `amount`, the `title`, the `details` (a second line, or `null`) and `createdAt`; `total` is the number of all transactions.

### Chat

There are two kinds of conversations, kept in the same `conversations` and `messages` tables. A class has one chat, created on first use, and two people have at most one direct conversation. `unread` is the number of messages from other people after the last one the user marked read.

The class chat is for the treasurer and the parents of children that joined the class (a child still waiting for approval does not count). Everyone else gets `404`, as for a class that does not exist. `GET /classes/{id}/chat` returns the class, its treasurer, the number of parents and `unread`. `GET` and `POST /classes/{id}/chat/messages` list and send messages, `POST /classes/{id}/chat/read` marks the chat as read.

`POST /conversations` takes a `userId` and returns the direct conversation with that person (`200` if it exists, `201` if it was just created, `403` if the user may not write to them). A parent or treasurer can write to the admins and to the treasurer and parents of their classes. An admin can start a conversation only with treasurers, but can answer anyone who wrote to them, and both people in an existing conversation can always write in it. `GET /conversations/candidates?q=` lists the people the user can start a conversation with, matched by name, class name or school, each with their `role` (`admin`, `treasurer` or `parent`) and the `className`, `school` and `childName` that apply. `GET /conversations?q=` lists the user's conversations, newest activity first, with the other person, the last message and `unread`. `GET /conversations/unread-count` is the total for the menu badge, direct conversations and class chats together.

`GET` and `POST /conversations/{id}/messages` and `POST /conversations/{id}/read` work like the class chat ones, and a conversation that is not the user's is `404`. A message is trimmed and must be 1 to 2000 characters. Messages come oldest first: without parameters it is the latest `limit` (1 to 100, default 50), `before=<message id>` loads older ones and `after=<message id>` newer ones, which is how a client polls for new messages.

### Tests

```sh
go test ./...
```

Database tests start a `postgres:18` container with testcontainers, so Docker must be running. `go test -short ./...` skips them.
