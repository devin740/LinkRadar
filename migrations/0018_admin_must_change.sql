-- The initial admin (admin / linkradar) must choose a new password at first login.
ALTER TABLE admin_users ADD COLUMN IF NOT EXISTS must_change_password boolean NOT NULL DEFAULT false;
