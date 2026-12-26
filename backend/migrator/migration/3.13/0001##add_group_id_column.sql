-- Add id column with UUID default for new rows
ALTER TABLE user_group ADD COLUMN IF NOT EXISTS id TEXT DEFAULT gen_random_uuid()::text;

-- Set NOT NULL constraint
ALTER TABLE user_group ALTER COLUMN id SET NOT NULL;

-- Drop the primary key constraint on email if it exists
ALTER TABLE user_group DROP CONSTRAINT IF EXISTS user_group_pkey;

-- Add primary key on id if not exists
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'user_group_pkey' AND conrelid = 'user_group'::regclass
    ) THEN
        ALTER TABLE user_group ADD PRIMARY KEY (id);
    END IF;
END $$;

-- Make email nullable
ALTER TABLE user_group ALTER COLUMN email DROP NOT NULL;

-- An email without '@' is the external ID of a synced group, by default its Entra object ID. Such a
-- group is looked up by id, so replace the random id that the column default gave it.
UPDATE user_group SET id = email, email = NULL WHERE email <> '' AND email NOT LIKE '%@%';

-- Create unique index on email (only for non-null values)
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_group_unique_email ON user_group(email) WHERE email IS NOT NULL;
