-- +goose Up
-- Posts and translations may use any of the 25 languages in post.Langs; the
-- application validates the code.
ALTER TABLE posts DROP CONSTRAINT IF EXISTS posts_lang_check;
ALTER TABLE post_translations DROP CONSTRAINT IF EXISTS post_translations_lang_check;

-- +goose Down
ALTER TABLE posts ADD CONSTRAINT posts_lang_check CHECK (lang IN ('uz','ru','en')) NOT VALID;
ALTER TABLE post_translations ADD CONSTRAINT post_translations_lang_check CHECK (lang IN ('uz','ru','en')) NOT VALID;
