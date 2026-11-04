# Wallyfin

A lightweight media server for TV shows and Movies.
Built in Go. Simple. Fast. No bloat.

Wallyfin is for people who just want to:
- put shows and movies in folders
- open a clean web UI
- play episodes and movies in the browser
- track what they watched

---

## Features

- TV show & Movie library from folder structure
- Login system with admin + normal users
- Per-user watch history
- Automatic poster + description scraping
- UI language: German / English
- Mobile-friendly interface
- SQLite database
- Docker support
- Single lightweight Go service

---

## Configuration (.env)

Create a .env file in the project root:

WALLYFIN_PORT=8088
WALLYFIN_MEDIA_ROOT=/path/to/media/TV Shows
WALLYFIN_MOVIES_ROOT=/path/to/media/Movies
WALLYFIN_DATA_DIR=data
WALLYFIN_ADMIN_USER=admin
WALLYFIN_ADMIN_PASSWORD=admin
TMDB_API_KEY=

---

## Expected Folder Structure

/media
├── TV Shows/
│   ├── Breaking Bad (2008)/
│   │   ├── Season 01/
│   │   │   ├── S01E01.mkv
│   │   │   └── S01E02.mkv
│   │   └── poster.jpg
│   └── Attack on Titan (2013)/
└── Movies/
    └── Inception (2010)/
        └── Inception.mkv

---

## Quick Start (Binary & Systemd)

Build:
go build -o dist/wallyfin-linux-amd64 .

Systemd Service Example (/etc/systemd/system/wallyfin.service):
[Unit]
Description=Wallyfin Media Server
After=network.target

[Service]
User=david
WorkingDirectory=/home/david/wallyfin
EnvironmentFile=/home/david/wallyfin/.env
ExecStart=/home/david/wallyfin/dist/wallyfin-linux-amd64
Restart=always

[Install]
WantedBy=multi-user.target
