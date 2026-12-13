// Package brand holds the product identity in one place.
// Copyright (c) 2026 Naveen P S. Licensed under the MIT License (see LICENSE).
//
// To rename the product, change these constants and APP in web/app.js.
package brand

const (
	// Name is the product display name.
	Name = "PrivaSpec"
	// Tagline is shown under the name in the GUI and the console banner.
	Tagline = "Zero-Cloud Speculative Decoding · Affordable Private AI for Indian MSMEs"
	// Academic identifies the project for the console banner.
	Academic = "NAVEEN P S | A22632825000120 | M.Sc. in Data Science · Amity University Jaipur · Minor Project"
	// Binary is the executable base name (PrivaSpec.exe on Windows).
	Binary = "PrivaSpec"
	// Repo is the GitHub repository.
	Repo = "https://github.com/psnaveengit/privaspec"
	// UserAgent is sent to GitHub / Hugging Face when downloading.
	UserAgent = Name + "/1.1 (+" + Repo + ")"
)
