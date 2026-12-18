package routes

import (
	"database/sql"
	"errors"
	"log"
	"strconv"

	"github.com/gofiber/fiber/v2"
)

// CreateConfigurationRequest is the payload for creating a configuration
type CreateConfigurationRequest struct {
	AlertWord   string `json:"alert_word"`
	AppDisguise string `json:"app_disguise"`
}

// UpdateConfigurationRequest is the payload for updating a configuration
type UpdateConfigurationRequest struct {
	AlertWord   string `json:"alert_word"`
	AppDisguise string `json:"app_disguise"`
}

// ConfigurationResponse is a configuration returned by the API
type ConfigurationResponse struct {
	ConfigID    int    `json:"config_id"`
	AlertWord   string `json:"alert_word"`
	AppDisguise string `json:"app_disguise"`
}

// RegisterConfigurationRoutes registers all configuration endpoints
func RegisterConfigurationRoutes(router fiber.Router, db *sql.DB, keyMiddleware fiber.Handler) {
	router.Post("/configurations", keyMiddleware, ProtectedRoute(), createConfiguration(db))
	router.Get("/configurations", keyMiddleware, ProtectedRoute(), listConfigurations(db))
	router.Get("/configurations/:id", keyMiddleware, ProtectedRoute(), getConfiguration(db))
	router.Put("/configurations/:id", keyMiddleware, ProtectedRoute(), updateConfiguration(db))
	router.Delete("/configurations/:id", keyMiddleware, ProtectedRoute(), deleteConfiguration(db))
}

// checkConfigurationOwnership resolves the owner of a configuration through
// users.config_id — the only link between a user and a configuration. It returns
// 0 when the caller owns the row.
func checkConfigurationOwnership(db *sql.DB, configID, userID int) (int, string) {
	var ownerID int
	err := db.QueryRow(`SELECT user_id FROM users WHERE config_id = ?`, configID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fiber.StatusNotFound, "Configuration non trouvée"
		}
		log.Printf("Erreur checkConfigurationOwnership: %v", err)
		return fiber.StatusInternalServerError, "Erreur serveur"
	}

	if ownerID != userID {
		return fiber.StatusForbidden, "Cette configuration ne vous appartient pas"
	}
	return 0, ""
}

// POST /api/v1/configurations — Creates a configuration
func createConfiguration(db *sql.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateConfigurationRequest
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Format JSON invalide"})
		}

		switch {
		case req.AlertWord == "":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "alert_word requis"})
		case req.AppDisguise == "":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "app_disguise requis"})
		}

		result, err := db.Exec(
			`INSERT INTO configurations (alert_word, app_disguise) VALUES (?, ?)`,
			req.AlertWord, req.AppDisguise,
		)
		if err != nil {
			log.Printf("Erreur SQL INSERT configuration: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Impossible de créer la configuration"})
		}

		newID, _ := result.LastInsertId()

		// The new configuration becomes the caller's own; without this link its
		// creator could never read or update it back.
		if _, err := db.Exec(`UPDATE users SET config_id = ? WHERE user_id = ?`, newID, getCurrentUserID(c)); err != nil {
			log.Printf("Erreur SQL association configuration: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Impossible d'associer la configuration"})
		}

		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"message":   "Configuration créée avec succès",
			"config_id": newID,
		})
	}
}

// GET /api/v1/configurations — Lists every configuration
func listConfigurations(db *sql.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		query := `SELECT config_id, alert_word, app_disguise
		          FROM configurations
		          WHERE config_id = (SELECT config_id FROM users WHERE user_id = ?)
		          ORDER BY config_id`
		rows, err := db.Query(query, getCurrentUserID(c))
		if err != nil {
			log.Printf("Erreur SQL listConfigurations: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Erreur serveur"})
		}
		defer rows.Close()

		configs := []ConfigurationResponse{}
		for rows.Next() {
			var cfg ConfigurationResponse
			if err := rows.Scan(&cfg.ConfigID, &cfg.AlertWord, &cfg.AppDisguise); err != nil {
				log.Printf("Erreur scan listConfigurations: %v", err)
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Erreur serveur"})
			}
			configs = append(configs, cfg)
		}
		if err := rows.Err(); err != nil {
			log.Printf("Erreur rows listConfigurations: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Erreur serveur"})
		}

		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"count": len(configs),
			"data":  configs,
		})
	}
}

// GET /api/v1/configurations/:id — Returns a configuration by its ID
func getConfiguration(db *sql.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.Atoi(c.Params("id"))
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID configuration invalide"})
		}

		userID := getCurrentUserID(c)
		if code, msg := checkConfigurationOwnership(db, id, userID); code != 0 {
			return c.Status(code).JSON(fiber.Map{"error": msg})
		}

		var cfg ConfigurationResponse
		query := `SELECT config_id, alert_word, app_disguise FROM configurations WHERE config_id = ?`
		err = db.QueryRow(query, id).Scan(&cfg.ConfigID, &cfg.AlertWord, &cfg.AppDisguise)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Configuration non trouvée"})
			}
			log.Printf("Erreur SQL getConfiguration: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Erreur serveur"})
		}

		return c.Status(fiber.StatusOK).JSON(cfg)
	}
}

// PUT /api/v1/configurations/:id — Updates a configuration
func updateConfiguration(db *sql.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.Atoi(c.Params("id"))
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID configuration invalide"})
		}

		var req UpdateConfigurationRequest
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Format JSON invalide"})
		}

		switch {
		case req.AlertWord == "":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "alert_word requis"})
		case req.AppDisguise == "":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "app_disguise requis"})
		}

		userID := getCurrentUserID(c)
		if code, msg := checkConfigurationOwnership(db, id, userID); code != 0 {
			return c.Status(code).JSON(fiber.Map{"error": msg})
		}

		result, err := db.Exec(
			`UPDATE configurations SET alert_word = ?, app_disguise = ? WHERE config_id = ?`,
			req.AlertWord, req.AppDisguise, id,
		)
		if err != nil {
			log.Printf("Erreur SQL UPDATE configuration: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Impossible de mettre à jour la configuration"})
		}

		affected, _ := result.RowsAffected()
		if affected == 0 {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Configuration non trouvée"})
		}

		return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Configuration mise à jour avec succès"})
	}
}

// DELETE /api/v1/configurations/:id — Deletes a configuration
func deleteConfiguration(db *sql.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.Atoi(c.Params("id"))
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID configuration invalide"})
		}

		userID := getCurrentUserID(c)
		if code, msg := checkConfigurationOwnership(db, id, userID); code != 0 {
			return c.Status(code).JSON(fiber.Map{"error": msg})
		}

		result, err := db.Exec(`DELETE FROM configurations WHERE config_id = ?`, id)
		if err != nil {
			log.Printf("Erreur SQL DELETE configuration: %v", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Erreur lors de la suppression de la configuration"})
		}

		affected, _ := result.RowsAffected()
		if affected == 0 {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Configuration non trouvée"})
		}

		return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Configuration supprimée avec succès"})
	}
}
