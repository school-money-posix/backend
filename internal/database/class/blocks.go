package class

const Blocked = `EXISTS (SELECT 1 FROM class_blocks WHERE class_id = classes.id AND unblocked_at IS NULL)`
