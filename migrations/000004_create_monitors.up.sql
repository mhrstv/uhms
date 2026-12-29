CREATE TABLE monitors (
    id BIGINT NOT NULL AUTO_INCREMENT,
    owner_id BIGINT NOT NULL,
    name VARCHAR(150) NOT NULL,
    type ENUM('http', 'tcp') NOT NULL,
    target VARCHAR(512) NOT NULL,
    method VARCHAR(10) NULL,
    expected_status INT NULL,
    interval_seconds INT NOT NULL DEFAULT 60,
    timeout_ms INT NOT NULL DEFAULT 5000,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    is_public BOOLEAN NOT NULL DEFAULT FALSE,
    current_status ENUM('unknown', 'up', 'down') NOT NULL DEFAULT 'unknown',
    consecutive_failures INT NOT NULL DEFAULT 0,
    next_check_at DATETIME(6) NULL,
    locked_until DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT monitors_owner_fk FOREIGN KEY (owner_id) REFERENCES users (id) ON DELETE CASCADE,
    INDEX monitors_owner_idx (owner_id, id),
    INDEX monitors_due_idx (enabled, next_check_at),
    CONSTRAINT monitors_timing_chk CHECK (
        interval_seconds BETWEEN 1 AND 86400 AND timeout_ms BETWEEN 1 AND interval_seconds * 1000
    ),
    CONSTRAINT monitors_protocol_chk CHECK (
        (type = 'http' AND method IS NOT NULL AND expected_status IS NOT NULL AND expected_status BETWEEN 100 AND 599)
        OR (type = 'tcp' AND method IS NULL AND expected_status IS NULL)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_as_ci;
