-- 0006 an approval is final for deletes too (D-06): its row cannot be deleted, and so
-- neither can the approved campaign, whose delete would cascade to it. 0005 guarded
-- updates only (the slice 4 review's m4).
CREATE TRIGGER approvals_not_deleted BEFORE DELETE ON approvals
	FOR EACH ROW EXECUTE FUNCTION approvals_are_final();
