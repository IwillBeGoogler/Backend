-- +goose Up
-- Short link /s/<code> for every post: 5 random base62 characters (VARCHAR(6) leaves room to grow).
ALTER TABLE posts ADD COLUMN short_code VARCHAR(6);

-- +goose StatementBegin
DO $$
DECLARE
	r RECORD;
	chars CONSTANT TEXT := 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
	c TEXT;
BEGIN
	FOR r IN SELECT id FROM posts WHERE short_code IS NULL LOOP
		LOOP
			c := '';
			FOR i IN 1..5 LOOP
				c := c || substr(chars, 1 + floor(random() * 62)::int, 1);
			END LOOP;
			EXIT WHEN NOT EXISTS (SELECT 1 FROM posts WHERE short_code = c);
		END LOOP;
		UPDATE posts SET short_code = c WHERE id = r.id;
	END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE posts ALTER COLUMN short_code SET NOT NULL;
ALTER TABLE posts ADD CONSTRAINT posts_short_code_key UNIQUE (short_code);

-- +goose Down
ALTER TABLE posts DROP COLUMN short_code;
