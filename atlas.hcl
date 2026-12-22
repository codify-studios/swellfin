env "local" {
  url = getenv("SWELLFIN_DATABASE_URL")

  migration {
    dir = "file://db/migrations"
  }
}
