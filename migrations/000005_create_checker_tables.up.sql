CREATE TABLE checks (
    id BIGINT NOT NULL AUTO_INCREMENT,
    monitor_id BIGINT NOT NULL,
    status ENUM('up', 'down') NOT NULL,
    status_code INT NULL,
    response_time_ms INT NOT NULL,
    error TEXT NULL,
    checked_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT checks_monitor_fk FOREIGN KEY (monitor_id) REFERENCES monitors (id) ON DELETE CASCADE,
    INDEX checks_monitor_time_idx (monitor_id, checked_at),
    INDEX checks_time_idx (checked_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE incidents (
    id BIGINT NOT NULL AUTO_INCREMENT,
    monitor_id BIGINT NOT NULL,
    started_at DATETIME(6) NOT NULL,
    resolved_at DATETIME(6) NULL,
    cause TEXT NOT NULL,
    acknowledged_by BIGINT NULL,
    PRIMARY KEY (id),
    CONSTRAINT incidents_monitor_fk FOREIGN KEY (monitor_id) REFERENCES monitors (id) ON DELETE CASCADE,
    CONSTRAINT incidents_user_fk FOREIGN KEY (acknowledged_by) REFERENCES users (id) ON DELETE SET NULL,
    INDEX incidents_monitor_resolved_idx (monitor_id, resolved_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE events (
    id BIGINT NOT NULL AUTO_INCREMENT,
    type VARCHAR(50) NOT NULL,
    monitor_id BIGINT NOT NULL,
    owner_id BIGINT NOT NULL,
    is_public BOOLEAN NOT NULL,
    payload JSON NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT events_monitor_fk FOREIGN KEY (monitor_id) REFERENCES monitors (id) ON DELETE CASCADE,
    INDEX events_created_idx (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
