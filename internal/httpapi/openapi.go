package httpapi

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/swaggest/swgui"
	"github.com/swaggest/swgui/v5emb"
)

func registerOpenAPI(r chi.Router) {
	ui := v5emb.NewHandlerWithConfig(swgui.Config{
		Title:       "UHMS API",
		BasePath:    "/docs",
		SwaggerJSON: "/openapi.yaml",
		SettingsUI:  map[string]string{"defaultModelsExpandDepth": "1"},
	})
	r.Get("/docs", ui.ServeHTTP)
	r.Get("/docs/*", ui.ServeHTTP)
	r.Get("/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		if _, err := io.WriteString(w, openAPI); err != nil {
			slog.ErrorContext(r.Context(), "writing OpenAPI specification", "error", err)
		}
	})
}

const openAPI = `openapi: 3.0.3
info:
  title: Uptime and Health Monitoring Service
  version: 0.1.0
  description: |
    Use the probes to distinguish a running API from one that can reach MySQL.
    Each response includes an X-Request-ID header for correlating errors with logs.
    JSON request bodies must be a single UTF-8 object of at most 1 MiB.
    Unknown and duplicate fields are rejected.

    | HTTP status | Error code | Meaning |
    | --- | --- | --- |
    | 400 | invalid_json | The JSON object does not match the expected structure. |
    | 401 | invalid_credentials | The email or password is incorrect. |
    | 401 | unauthorized | A valid bearer token is required. |
    | 403 | forbidden | The account does not have permission for this action. |
    | 403 | invalid_current_password | Confirm a sensitive change with the current password. |
    | 404 | not_found | No endpoint matches the path. |
    | 404 | user_not_found | The requested user does not exist. |
    | 404 | monitor_not_found | The requested monitor does not exist. |
    | 404 | incident_not_found | The requested incident does not exist. |
    | 404 | channel_not_found | The requested alert channel does not exist. |
    | 405 | method_not_allowed | Check the Allow response header for supported methods. |
    | 409 | email_taken | This email address is already registered. |
    | 413 | payload_too_large | The body exceeds 1 MiB. |
    | 415 | unsupported_media_type | Send UTF-8 JSON with the application/json media type. |
    | 422 | validation_failed | Check error.fields for the failed rules and JSON field paths. |
    | 429 | rate_limited | Wait for the number of seconds in the Retry-After header. |
    | 500 | internal_error | The server encountered an unexpected error. |
    | 503 | database_unavailable | MySQL did not respond successfully. |
servers:
  - url: /
paths:
  /api/register:
    post:
      operationId: registerUser
      tags: [Users]
      summary: Register a user account
      description: |
        Anyone can register. The server assigns the user role and generates the ID.
        Names and email are trimmed. Email is stored in lowercase and must be unique.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/RegisterRequest'
      responses:
        '201':
          description: The newly registered user.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '409':
          $ref: '#/components/responses/EmailTaken'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/login:
    post:
      operationId: login
      tags: [Users]
      summary: Sign in with email and password
      description: |
        Returns a signed JWT for use as a bearer token. The default lifetime is one hour.
        Each API instance allows five immediate login attempts per IP address.
        One attempt is restored every 12 seconds.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/LoginRequest'
      responses:
        '200':
          description: The JWT and its expiration time.
          headers:
            Cache-Control:
              $ref: '#/components/headers/NoStore'
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/LoginResponse'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          description: The email or password is incorrect.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ErrorResponse'
              example:
                error:
                  code: invalid_credentials
                  message: The email or password is incorrect.
                  request_id: request-123
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '429':
          description: Too many login attempts from this IP address.
          headers:
            Retry-After:
              description: Seconds to wait before trying again.
              schema:
                type: integer
                minimum: 1
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ErrorResponse'
              example:
                error:
                  code: rate_limited
                  message: Too many login attempts. Try again later.
                  request_id: request-123
        '500':
          $ref: '#/components/responses/InternalError'
  /api/logout:
    post:
      operationId: logout
      tags: [Users]
      summary: Revoke the current session
      description: |
        Send the JWT from login in the Authorization header using the Bearer scheme.
        Only the presented token is revoked. Other sessions remain active.
      security:
        - bearerAuth: []
      responses:
        '204':
          description: The token has been revoked until its expiration.
        '401':
          $ref: '#/components/responses/Unauthorized'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/users:
    get:
      operationId: listUsers
      tags: [Users]
      summary: List users as an administrator
      description: Results are ordered by ID. Name and email match case-insensitive substrings. Filters are combined.
      security:
        - bearerAuth: []
      parameters:
        - in: query
          name: name
          schema: {type: string, maxLength: 255}
          description: Search the full name.
        - in: query
          name: email
          schema: {type: string, maxLength: 255}
        - in: query
          name: role
          schema:
            $ref: '#/components/schemas/Role'
        - $ref: '#/components/parameters/Page'
        - $ref: '#/components/parameters/PageSize'
      responses:
        '200':
          description: A page of matching users and the total matching count.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/UserList'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    post:
      operationId: createUser
      tags: [Users]
      summary: Create an account with a role as an administrator
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/CreateUserRequest'
      responses:
        '201':
          $ref: '#/components/responses/UserProfile'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '409':
          $ref: '#/components/responses/EmailTaken'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/users/{userId}:
    parameters:
      - name: userId
        in: path
        required: true
        schema: {type: integer, format: int64, minimum: 1}
    get:
      operationId: getUser
      tags: [Users]
      summary: View your own profile or any profile as an administrator
      security:
        - bearerAuth: []
      responses:
        '200':
          $ref: '#/components/responses/UserProfile'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/UserNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    put:
      operationId: updateUser
      tags: [Users]
      summary: Update your own profile or any profile as an administrator
      description: |
        Supply at least one field to change. Omitted fields keep their values.
        Only administrators can assign roles. Changing your own email or password
        requires current_password. An administrator can reset another user's credentials.
        Changing email, password or role ends all sessions for the affected user.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/UpdateUserRequest'
      responses:
        '200':
          $ref: '#/components/responses/UserProfile'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/UserNotFound'
        '409':
          $ref: '#/components/responses/EmailTaken'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    delete:
      operationId: deleteUser
      tags: [Users]
      summary: Delete your own account or any account as an administrator
      security:
        - bearerAuth: []
      responses:
        '204':
          description: The account was deleted and its sessions are invalid.
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/UserNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/monitors:
    get:
      operationId: listMonitors
      tags: [Monitors]
      summary: List your monitors or all monitors as an administrator
      description: Results are ordered by ID. Public visibility does not grant management access.
      security:
        - bearerAuth: []
      parameters:
        - $ref: '#/components/parameters/Page'
        - $ref: '#/components/parameters/PageSize'
      responses:
        '200':
          description: A page of monitors and the total visible count.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/MonitorList'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    post:
      operationId: createMonitor
      tags: [Monitors]
      summary: Create an HTTP or TCP monitor
      description: |
        The signed-in account owns the monitor. Monitors start enabled and private.
        The default interval is 60 seconds. The default timeout is 5000 ms or the
        interval if shorter. HTTP checks default to GET and expect status 200.
        Omit method and expected_status for TCP checks.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/CreateMonitorRequest'
            examples:
              http:
                value:
                  name: Website
                  type: http
                  target: https://example.org/health
                  method: GET
                  expected_status: 200
                  interval_seconds: 60
                  timeout_ms: 5000
              tcp:
                value:
                  name: Database
                  type: tcp
                  target: db.example.org:3306
                  enabled: false
      responses:
        '201':
          $ref: '#/components/responses/Monitor'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/monitors/{monitorId}:
    parameters:
      - $ref: '#/components/parameters/MonitorId'
    get:
      operationId: getMonitor
      tags: [Monitors]
      summary: Read a monitor as its owner or an administrator
      security:
        - bearerAuth: []
      responses:
        '200':
          $ref: '#/components/responses/Monitor'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/MonitorNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    put:
      operationId: updateMonitor
      tags: [Monitors]
      summary: Edit, pause or resume a monitor as its owner or an administrator
      description: |
        Provide at least one setting. Omitted settings are preserved.
        Set enabled to false to pause or true to resume immediately.
        Changing the type requires a compatible target. Switching to TCP clears HTTP settings.
        Changes to the target, type, method, expected status or timeout reset the health state.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/MonitorChanges'
            examples:
              pause:
                value: {enabled: false}
              resume:
                value: {enabled: true}
              edit:
                value: {interval_seconds: 30, timeout_ms: 2000, is_public: true}
      responses:
        '200':
          $ref: '#/components/responses/Monitor'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/MonitorNotFound'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    delete:
      operationId: deleteMonitor
      tags: [Monitors]
      summary: Delete a monitor as its owner or an administrator
      security:
        - bearerAuth: []
      responses:
        '204':
          description: The monitor was deleted.
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/MonitorNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/monitors/{monitorId}/checks:
    parameters:
      - $ref: '#/components/parameters/MonitorId'
    get:
      operationId: listMonitorChecks
      tags: [Monitors]
      summary: Read check history as the monitor owner or an administrator
      description: Checks are ordered by check time, newest first. Higher IDs come first when timestamps match.
      security:
        - bearerAuth: []
      parameters:
        - $ref: '#/components/parameters/Page'
        - $ref: '#/components/parameters/PageSize'
      responses:
        '200':
          description: A page of check results and the total count for this monitor.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/CheckList'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/MonitorNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/monitors/{monitorId}/stats:
    parameters:
      - $ref: '#/components/parameters/MonitorId'
    get:
      operationId: getMonitorStats
      tags: [Monitors]
      summary: Read monitor statistics as the owner or an administrator
      description: |
        The rolling range ends at the current UTC time and includes both endpoints.
        Uptime is the percentage of checks that succeeded. Average response time
        includes failed checks. Both values are rounded to two decimal places
        and are null when there are no checks in the range.
      security:
        - bearerAuth: []
      parameters:
        - name: range
          in: query
          schema: {type: string, enum: [24h, 7d, 30d], default: 24h}
      responses:
        '200':
          description: The monitor's check counts, uptime and average response time.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/MonitorStats'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/MonitorNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/incidents:
    get:
      operationId: listIncidents
      tags: [Incidents]
      summary: List incidents for your monitors or all monitors as an administrator
      description: |
        Incidents are sorted by start time, newest first, then by descending ID.
        Filters apply together. Dates refer to the UTC day the incident started.
        Use date for one day or from and to for an inclusive range.
        Acknowledging an incident leaves its open or resolved status unchanged.
      security:
        - bearerAuth: []
      parameters:
        - $ref: '#/components/parameters/Page'
        - $ref: '#/components/parameters/PageSize'
        - name: status
          in: query
          schema: {type: string, enum: [open, resolved]}
        - name: monitor_id
          in: query
          schema: {type: integer, format: int64, minimum: 1}
        - name: acknowledged
          in: query
          schema: {type: boolean}
        - name: date
          in: query
          description: A single UTC date. Omit from and to when using this filter.
          schema: {type: string, format: date}
        - name: from
          in: query
          description: Earliest start time. A date includes the entire day.
          schema:
            $ref: '#/components/schemas/IncidentTime'
        - name: to
          in: query
          description: Latest start time. A date includes the entire day.
          schema:
            $ref: '#/components/schemas/IncidentTime'
      responses:
        '200':
          description: Matching incidents and the total count before pagination.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/IncidentList'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/incidents/{incidentId}:
    parameters:
      - name: incidentId
        in: path
        required: true
        schema: {type: integer, format: int64, minimum: 1}
    get:
      operationId: getIncident
      tags: [Incidents]
      summary: Read an incident as the monitor owner or an administrator
      security:
        - bearerAuth: []
      responses:
        '200':
          $ref: '#/components/responses/Incident'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/IncidentNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    put:
      operationId: acknowledgeIncident
      tags: [Incidents]
      summary: Acknowledge an incident as the monitor owner or an administrator
      description: |
        The first acknowledgement records the signed-in user. Repeated requests
        return the incident with its original acknowledgement. Open and resolved
        incidents can both be acknowledged. Only the checker resolves incidents.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [acknowledged]
              properties:
                acknowledged: {type: boolean, enum: [true]}
            example: {acknowledged: true}
      responses:
        '200':
          $ref: '#/components/responses/Incident'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/IncidentNotFound'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/channels:
    get:
      operationId: listChannels
      tags: [Alert channels]
      summary: List your webhook alert channels
      description: Returns enabled and disabled channels in ascending ID order. Administrators also see only their own channels.
      security:
        - bearerAuth: []
      parameters:
        - $ref: '#/components/parameters/Page'
        - $ref: '#/components/parameters/PageSize'
      responses:
        '200':
          description: A page of channels and the total count for the signed-in user.
          headers:
            Cache-Control:
              $ref: '#/components/headers/NoStore'
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ChannelList'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    post:
      operationId: createChannel
      tags: [Alert channels]
      summary: Add a webhook for your incident notifications
      description: The signed-in user owns the channel. The type defaults to webhook and the channel starts enabled unless explicitly disabled.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              allOf:
                - $ref: '#/components/schemas/ChannelChanges'
                - type: object
                  required: [url]
            example:
              type: webhook
              url: https://alerts.example.org/hooks/uptime
              enabled: true
      responses:
        '201':
          $ref: '#/components/responses/Channel'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /api/channels/{channelId}:
    parameters:
      - name: channelId
        in: path
        required: true
        schema: {type: integer, format: int64, minimum: 1}
    get:
      operationId: getChannel
      tags: [Alert channels]
      summary: Read one of your webhook alert channels
      security:
        - bearerAuth: []
      responses:
        '200':
          $ref: '#/components/responses/Channel'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/ChannelNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    put:
      operationId: updateChannel
      tags: [Alert channels]
      summary: Change a webhook URL or enable or disable a channel
      description: Only the owner can update the channel. Provide url, enabled or both. Omitted settings are preserved.
      security:
        - bearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/ChannelChanges'
            examples:
              disable:
                value: {enabled: false}
              changeDestination:
                value: {url: https://alerts.example.org/hooks/replacement, enabled: true}
      responses:
        '200':
          $ref: '#/components/responses/Channel'
        '400':
          $ref: '#/components/responses/InvalidJSON'
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/ChannelNotFound'
        '413':
          $ref: '#/components/responses/PayloadTooLarge'
        '415':
          $ref: '#/components/responses/UnsupportedMediaType'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
    delete:
      operationId: deleteChannel
      tags: [Alert channels]
      summary: Delete one of your webhook alert channels
      security:
        - bearerAuth: []
      responses:
        '204':
          description: The channel was deleted.
        '401':
          $ref: '#/components/responses/Unauthorized'
        '403':
          $ref: '#/components/responses/Forbidden'
        '404':
          $ref: '#/components/responses/ChannelNotFound'
        '422':
          $ref: '#/components/responses/ValidationFailed'
        '500':
          $ref: '#/components/responses/InternalError'
  /healthz:
    get:
      operationId: checkLiveness
      tags: [Operations]
      summary: Check whether the API is running
      responses:
        '200':
          description: The API is serving requests. This probe does not contact MySQL.
        '500':
          $ref: '#/components/responses/InternalError'
  /readyz:
    get:
      operationId: checkReadiness
      tags: [Operations]
      summary: Check whether the API can reach MySQL
      responses:
        '200':
          description: MySQL responded within two seconds.
        '503':
          description: MySQL is unavailable or the probe timed out.
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ErrorResponse'
              example:
                error:
                  code: database_unavailable
                  message: The database is temporarily unavailable.
                  request_id: request-123
        '500':
          $ref: '#/components/responses/InternalError'
  /metrics:
    get:
      operationId: getMetrics
      tags: [Operations]
      summary: Scrape Prometheus metrics
      responses:
        '200':
          description: Go runtime and process metrics.
          content:
            text/plain:
              schema:
                type: string
  /docs:
    get:
      operationId: getSwaggerUI
      tags: [API reference]
      summary: Open Swagger UI
      responses:
        '200':
          description: Interactive API reference.
          content:
            text/html:
              schema:
                type: string
  /openapi.yaml:
    get:
      operationId: getOpenAPI
      tags: [API reference]
      summary: Download the OpenAPI specification
      responses:
        '200':
          description: OpenAPI 3 specification in YAML.
          content:
            application/yaml:
              schema:
                type: string
components:
  headers:
    NoStore:
      schema: {type: string, enum: [no-store]}
  parameters:
    MonitorId:
      name: monitorId
      in: path
      required: true
      schema: {type: integer, format: int64, minimum: 1}
    Page:
      name: page
      in: query
      schema: {type: integer, minimum: 1, default: 1}
    PageSize:
      name: page_size
      in: query
      schema: {type: integer, minimum: 1, maximum: 100, default: 20}
  securitySchemes:
    bearerAuth:
      type: http
      scheme: bearer
      bearerFormat: JWT
  schemas:
    Email:
      type: string
      format: email
      maxLength: 255
      example: ada@example.org
    FirstName:
      type: string
      minLength: 1
      maxLength: 100
      example: Ada
    LastName:
      type: string
      minLength: 1
      maxLength: 100
      example: Lovelace
    NewPassword:
      type: string
      format: password
      writeOnly: true
      minLength: 8
      maxLength: 72
      description: At least 8 characters and at most 72 UTF-8 bytes. Cannot consist entirely of whitespace.
    Role:
      type: string
      enum: [user, admin]
    RegisterRequest:
      type: object
      additionalProperties: false
      required: [email, first_name, last_name, password]
      properties:
        email:
          $ref: '#/components/schemas/Email'
        first_name:
          $ref: '#/components/schemas/FirstName'
        last_name:
          $ref: '#/components/schemas/LastName'
        password:
          $ref: '#/components/schemas/NewPassword'
    CreateUserRequest:
      type: object
      additionalProperties: false
      required: [email, first_name, last_name, password, role]
      properties:
        email:
          $ref: '#/components/schemas/Email'
        first_name:
          $ref: '#/components/schemas/FirstName'
        last_name:
          $ref: '#/components/schemas/LastName'
        password:
          $ref: '#/components/schemas/NewPassword'
        role:
          $ref: '#/components/schemas/Role'
    UpdateUserRequest:
      type: object
      additionalProperties: false
      minProperties: 1
      properties:
        email:
          $ref: '#/components/schemas/Email'
        first_name:
          $ref: '#/components/schemas/FirstName'
        last_name:
          $ref: '#/components/schemas/LastName'
        password:
          $ref: '#/components/schemas/NewPassword'
        current_password:
          type: string
          format: password
          writeOnly: true
          maxLength: 72
          description: Confirm your own email or password change with your current password.
        role:
          $ref: '#/components/schemas/Role'
    UserList:
      type: object
      additionalProperties: false
      required: [users, page, page_size, total]
      properties:
        users:
          type: array
          items:
            $ref: '#/components/schemas/User'
        page: {type: integer, minimum: 1}
        page_size: {type: integer, minimum: 1, maximum: 100}
        total: {type: integer, format: int64, minimum: 0}
    LoginRequest:
      type: object
      additionalProperties: false
      required: [email, password]
      properties:
        email:
          type: string
          format: email
          maxLength: 255
          example: ada@example.org
        password:
          type: string
          format: password
          writeOnly: true
          minLength: 1
          maxLength: 72
          description: At most 72 UTF-8 bytes. Whitespace is preserved.
    LoginResponse:
      type: object
      additionalProperties: false
      required: [token, expires_at]
      properties:
        token:
          type: string
          minLength: 1
          description: Signed bearer JWT with the user ID, role, token ID, issue time and expiration.
        expires_at:
          type: string
          format: date-time
    User:
      type: object
      additionalProperties: false
      required: [id, email, first_name, last_name, role, created_at, updated_at]
      properties:
        id:
          type: integer
          format: int64
          minimum: 1
        email:
          type: string
          format: email
        first_name:
          type: string
        last_name:
          type: string
        role:
          $ref: '#/components/schemas/Role'
        created_at:
          type: string
          format: date-time
        updated_at:
          type: string
          format: date-time
    CreateMonitorRequest:
      allOf:
        - $ref: '#/components/schemas/MonitorChanges'
        - type: object
          required: [name, type, target]
    MonitorChanges:
      type: object
      additionalProperties: false
      minProperties: 1
      properties:
        name: {type: string, minLength: 1, maxLength: 150}
        type: {type: string, enum: [http, tcp]}
        target:
          type: string
          minLength: 1
          maxLength: 512
          description: Absolute HTTP or HTTPS URL without credentials or fragment, or TCP host and port such as db.example.org:3306 or [::1]:8080.
        method:
          type: string
          enum: [GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS]
          description: HTTP only.
        expected_status:
          type: integer
          minimum: 100
          maximum: 599
          description: HTTP only.
        interval_seconds: {type: integer, minimum: 1, maximum: 86400}
        timeout_ms:
          type: integer
          minimum: 1
          maximum: 86400000
          description: Cannot exceed the check interval in milliseconds.
        enabled: {type: boolean}
        is_public: {type: boolean}
    Monitor:
      type: object
      additionalProperties: false
      required: [id, owner_id, name, type, target, interval_seconds, timeout_ms, enabled, is_public, current_status, consecutive_failures, next_check_at, created_at, updated_at]
      properties:
        id: {type: integer, format: int64, minimum: 1}
        owner_id: {type: integer, format: int64, minimum: 1}
        name: {type: string}
        type: {type: string, enum: [http, tcp]}
        target: {type: string}
        method: {type: string}
        expected_status: {type: integer}
        interval_seconds: {type: integer}
        timeout_ms: {type: integer}
        enabled: {type: boolean}
        is_public: {type: boolean}
        current_status: {type: string, enum: [unknown, up, down]}
        consecutive_failures: {type: integer, minimum: 0}
        next_check_at:
          type: string
          format: date-time
          nullable: true
          description: Null while paused.
        created_at: {type: string, format: date-time}
        updated_at: {type: string, format: date-time}
    MonitorList:
      type: object
      additionalProperties: false
      required: [monitors, page, page_size, total]
      properties:
        monitors:
          type: array
          items:
            $ref: '#/components/schemas/Monitor'
        page: {type: integer, minimum: 1}
        page_size: {type: integer, minimum: 1, maximum: 100}
        total: {type: integer, format: int64, minimum: 0}
    Check:
      type: object
      additionalProperties: false
      required: [id, monitor_id, status, status_code, response_time_ms, error, checked_at]
      properties:
        id: {type: integer, format: int64, minimum: 1}
        monitor_id: {type: integer, format: int64, minimum: 1}
        status:
          type: string
          enum: [up, down]
          description: Individual probe result before applying the consecutive failure threshold.
        status_code:
          type: integer
          nullable: true
          description: HTTP status code, or null for TCP checks and requests without an HTTP response.
        response_time_ms: {type: integer, format: int64, minimum: 0}
        error: {type: string, nullable: true}
        checked_at: {type: string, format: date-time}
    CheckList:
      type: object
      additionalProperties: false
      required: [checks, page, page_size, total]
      properties:
        checks:
          type: array
          items:
            $ref: '#/components/schemas/Check'
        page: {type: integer, minimum: 1}
        page_size: {type: integer, minimum: 1, maximum: 100}
        total: {type: integer, format: int64, minimum: 0}
    MonitorStats:
      type: object
      additionalProperties: false
      required: [monitor_id, range, total_checks, successful_checks, failed_checks, uptime_percentage, average_response_time_ms]
      properties:
        monitor_id: {type: integer, format: int64, minimum: 1}
        range: {type: string, enum: [24h, 7d, 30d]}
        total_checks: {type: integer, format: int64, minimum: 0}
        successful_checks: {type: integer, format: int64, minimum: 0}
        failed_checks: {type: integer, format: int64, minimum: 0}
        uptime_percentage: {type: number, minimum: 0, maximum: 100, nullable: true}
        average_response_time_ms: {type: number, minimum: 0, nullable: true}
    IncidentTime:
      description: A UTC calendar date or an RFC 3339 timestamp with a time zone.
      oneOf:
        - {type: string, format: date}
        - {type: string, format: date-time}
    Incident:
      type: object
      additionalProperties: false
      required: [id, monitor_id, status, started_at, resolved_at, cause, acknowledged, acknowledged_by]
      properties:
        id: {type: integer, format: int64, minimum: 1}
        monitor_id: {type: integer, format: int64, minimum: 1}
        status: {type: string, enum: [open, resolved]}
        started_at: {type: string, format: date-time}
        resolved_at: {type: string, format: date-time, nullable: true}
        cause: {type: string}
        acknowledged: {type: boolean}
        acknowledged_by: {type: integer, format: int64, minimum: 1, nullable: true}
    IncidentList:
      type: object
      additionalProperties: false
      required: [incidents, page, page_size, total]
      properties:
        incidents:
          type: array
          items:
            $ref: '#/components/schemas/Incident'
        page: {type: integer, minimum: 1}
        page_size: {type: integer, minimum: 1, maximum: 100}
        total: {type: integer, format: int64, minimum: 0}
    ChannelChanges:
      type: object
      additionalProperties: false
      anyOf:
        - required: [url]
        - required: [enabled]
      properties:
        type: {type: string, enum: [webhook]}
        url:
          type: string
          format: uri
          minLength: 1
          maxLength: 512
          description: Absolute HTTP or HTTPS URL without embedded credentials or a fragment.
        enabled: {type: boolean}
    Channel:
      type: object
      additionalProperties: false
      required: [id, owner_id, type, url, enabled, created_at, updated_at]
      properties:
        id: {type: integer, format: int64, minimum: 1}
        owner_id: {type: integer, format: int64, minimum: 1}
        type: {type: string, enum: [webhook]}
        url: {type: string, format: uri, minLength: 1, maxLength: 512}
        enabled: {type: boolean}
        created_at: {type: string, format: date-time}
        updated_at: {type: string, format: date-time}
    ChannelList:
      type: object
      additionalProperties: false
      required: [channels, page, page_size, total]
      properties:
        channels:
          type: array
          items:
            $ref: '#/components/schemas/Channel'
        page: {type: integer, minimum: 1}
        page_size: {type: integer, minimum: 1, maximum: 100}
        total: {type: integer, format: int64, minimum: 0}
    ErrorResponse:
      type: object
      additionalProperties: false
      required: [error]
      properties:
        error:
          type: object
          additionalProperties: false
          required: [code, message, request_id]
          properties:
            code:
              type: string
              description: Stable error identifier for client logic.
            message:
              type: string
            request_id:
              type: string
              minLength: 1
              description: The value of the X-Request-ID response header.
            fields:
              type: array
              items:
                $ref: '#/components/schemas/FieldError'
    FieldError:
      type: object
      additionalProperties: false
      required: [field, rule]
      properties:
        field:
          type: string
          minLength: 1
          description: JSON field path, including any array indexes.
        rule:
          type: string
          description: The validation rule that failed.
        parameter:
          type: string
          description: The rule's constraint, such as a minimum length.
  responses:
    Channel:
      description: The owner's webhook alert channel.
      headers:
        Cache-Control:
          $ref: '#/components/headers/NoStore'
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Channel'
    ChannelNotFound:
      description: The requested alert channel does not exist.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: channel_not_found
              message: The requested alert channel does not exist.
              request_id: request-123
    Incident:
      description: The incident with its current status and acknowledgement.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Incident'
    IncidentNotFound:
      description: The requested incident does not exist.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: incident_not_found
              message: The requested incident does not exist.
              request_id: request-123
    Monitor:
      description: The monitor configuration and current health state.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Monitor'
    MonitorNotFound:
      description: The requested monitor does not exist.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: monitor_not_found
              message: The requested monitor does not exist.
              request_id: request-123
    UserProfile:
      description: The user profile.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/User'
    Forbidden:
      description: Access is denied or the current password is missing or incorrect.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: forbidden
              message: You do not have permission to perform this action.
              request_id: request-123
    UserNotFound:
      description: The requested user does not exist.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: user_not_found
              message: The requested user does not exist.
              request_id: request-123
    EmailTaken:
      description: This email address is already registered.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: email_taken
              message: This email address is already registered.
              request_id: request-123
    Unauthorized:
      description: The bearer token is missing, invalid, expired or revoked.
      headers:
        WWW-Authenticate:
          schema:
            type: string
          example: Bearer
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: unauthorized
              message: A valid bearer token is required.
              request_id: request-123
    InvalidJSON:
      description: The body is missing, malformed or does not match the request shape (400).
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: invalid_json
              message: Send one valid JSON object with only the expected fields and types.
              request_id: request-123
    PayloadTooLarge:
      description: The body exceeds 1 MiB (413).
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: payload_too_large
              message: The request body exceeds 1 MiB.
              request_id: request-123
    UnsupportedMediaType:
      description: Expected UTF-8 application/json (415).
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: unsupported_media_type
              message: Send UTF-8 JSON with Content-Type application/json.
              request_id: request-123
    ValidationFailed:
      description: One or more request fields failed validation (422).
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: validation_failed
              message: One or more fields are invalid.
              request_id: request-123
              fields:
                - field: email
                  rule: email
    InternalError:
      description: The API encountered an unexpected error.
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/ErrorResponse'
          example:
            error:
              code: internal_error
              message: An unexpected error occurred.
              request_id: request-123
`
