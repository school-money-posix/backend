package fundraiser

const Blocked = `(fundraisers.closed_at IS NULL AND (
	EXISTS (SELECT 1 FROM fundraiser_blocks WHERE fundraiser_id = fundraisers.id AND unblocked_at IS NULL)
	OR EXISTS (SELECT 1 FROM class_blocks WHERE class_id = fundraisers.class_id AND unblocked_at IS NULL)
	OR EXISTS (SELECT 1 FROM user_blocks WHERE unblocked_at IS NULL
		AND user_id = (SELECT treasurer_id FROM classes WHERE id = fundraisers.class_id))))`
