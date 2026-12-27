package class

import "errors"

var ErrBlocked = errors.New("class is blocked")

const Blocked = `EXISTS (SELECT 1 FROM class_blocks WHERE class_id = classes.id AND unblocked_at IS NULL)`
