CREATE TABLE revoked_tokens (
    jti VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    PRIMARY KEY (jti),
    INDEX revoked_tokens_expires_at_idx (expires_at)
) ENGINE=InnoDB;
