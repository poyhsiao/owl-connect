package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const spotifyAPIBaseURL = "https://api.spotify.com/v1"

type SpotifyRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var spotifyRequiredFields = map[string][]string{
	"spotify.add_item_to_playback_queue":          []string{"uri"},
	"spotify.add_items_to_playlist":               []string{"playlistId", "uris"},
	"spotify.change_playlist_details":             []string{"playlistId"},
	"spotify.check_saved_albums":                  []string{"albumIds"},
	"spotify.check_saved_audiobooks":              []string{"audiobookIds"},
	"spotify.check_saved_episodes":                []string{"episodeIds"},
	"spotify.check_saved_shows":                   []string{"showIds"},
	"spotify.check_saved_tracks":                  []string{"trackIds"},
	"spotify.check_user_follows_artists_or_users": []string{"type", "ids"},
	"spotify.check_users_follow_playlist":         []string{"playlistId", "userIds"},
	"spotify.create_playlist":                     []string{"userId", "name"},
	"spotify.follow_artists_or_users":             []string{"type", "ids"},
	"spotify.follow_playlist":                     []string{"playlistId"},
	"spotify.get_album":                           []string{"albumId"},
	"spotify.get_album_tracks":                    []string{"albumId"},
	"spotify.get_artist":                          []string{"artistId"},
	"spotify.get_artist_albums":                   []string{"artistId"},
	"spotify.get_artist_related_artists":          []string{"artistId"},
	"spotify.get_artist_top_tracks":               []string{"artistId", "market"},
	"spotify.get_audiobook":                       []string{"audiobookId"},
	"spotify.get_audiobook_chapters":              []string{"audiobookId"},
	"spotify.get_available_devices":               nil,
	"spotify.get_available_genre_seeds":           nil,
	"spotify.get_available_markets":               nil,
	"spotify.get_browse_categories":               nil,
	"spotify.get_browse_category":                 []string{"categoryId"},
	"spotify.get_category_playlists":              []string{"categoryId"},
	"spotify.get_chapter":                         []string{"chapterId"},
	"spotify.get_current_user_playlists":          nil,
	"spotify.get_current_user_profile":            nil,
	"spotify.get_currently_playing_track":         nil,
	"spotify.get_episode":                         []string{"episodeId"},
	"spotify.get_featured_playlists":              nil,
	"spotify.get_followed_artists":                nil,
	"spotify.get_new_releases":                    nil,
	"spotify.get_playback_state":                  nil,
	"spotify.get_playlist":                        []string{"playlistId"},
	"spotify.get_playlist_cover_image":            []string{"playlistId"},
	"spotify.get_playlist_items":                  []string{"playlistId"},
	"spotify.get_recently_played_tracks":          nil,
	"spotify.get_recommendations":                 nil,
	"spotify.get_several_albums":                  []string{"albumIds"},
	"spotify.get_several_artists":                 []string{"artistIds"},
	"spotify.get_several_audiobooks":              []string{"audiobookIds"},
	"spotify.get_several_chapters":                []string{"chapterIds"},
	"spotify.get_several_episodes":                []string{"episodeIds"},
	"spotify.get_several_shows":                   []string{"showIds"},
	"spotify.get_several_track_audio_features":    []string{"trackIds"},
	"spotify.get_several_tracks":                  []string{"trackIds"},
	"spotify.get_show":                            []string{"showId"},
	"spotify.get_show_episodes":                   []string{"showId"},
	"spotify.get_track":                           []string{"trackId"},
	"spotify.get_track_audio_analysis":            []string{"trackId"},
	"spotify.get_track_audio_features":            []string{"trackId"},
	"spotify.get_user_playlists":                  []string{"userId"},
	"spotify.get_user_profile":                    []string{"userId"},
	"spotify.get_user_queue":                      nil,
	"spotify.get_user_saved_albums":               nil,
	"spotify.get_user_saved_audiobooks":           nil,
	"spotify.get_user_saved_episodes":             nil,
	"spotify.get_user_saved_shows":                nil,
	"spotify.get_user_saved_tracks":               nil,
	"spotify.get_user_top_artists":                nil,
	"spotify.get_user_top_tracks":                 nil,
	"spotify.pause_playback":                      nil,
	"spotify.remove_playlist_items":               []string{"playlistId", "items"},
	"spotify.remove_user_s_saved_audiobooks":      []string{"audiobookIds"},
	"spotify.remove_user_s_saved_episodes":        []string{"episodeIds"},
	"spotify.remove_user_s_saved_shows":           []string{"showIds"},
	"spotify.remove_user_s_saved_tracks":          []string{"trackIds"},
	"spotify.remove_users_saved_albums":           []string{"albumIds"},
	"spotify.save_albums_for_current_user":        []string{"albumIds"},
	"spotify.save_audiobooks_for_current_user":    []string{"audiobookIds"},
	"spotify.save_episodes_for_current_user":      []string{"episodeIds"},
	"spotify.save_shows_for_current_user":         []string{"showIds"},
	"spotify.save_tracks_for_current_user":        []string{"trackIds"},
	"spotify.search_items":                        []string{"query", "types"},
	"spotify.seek_to_position":                    []string{"positionMs"},
	"spotify.set_playback_volume":                 []string{"volumePercent"},
	"spotify.set_repeat_mode":                     []string{"state"},
	"spotify.skip_to_next":                        nil,
	"spotify.skip_to_previous":                    nil,
	"spotify.start_resume_playback":               nil,
	"spotify.toggle_playback_shuffle":             []string{"state"},
	"spotify.transfer_playback":                   []string{"deviceIds"},
	"spotify.unfollow_artists_or_users":           []string{"type", "ids"},
	"spotify.unfollow_playlist":                   []string{"playlistId"},
	"spotify.update_playlist_items":               []string{"playlistId"},
}

var spotifyRoutes = map[string]SpotifyRoute{
	"spotify.add_item_to_playback_queue": {
		Method: "POST",
		Path:   "/add-item-to-playback-queue",
		Body:   []string{"uri", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.add_items_to_playlist": {
		Method: "POST",
		Path:   "/add-items-to-playlist",
		Body:   []string{"playlistId", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.change_playlist_details": {
		Method: "POST",
		Path:   "/change-playlist-details",
		Body:   []string{"playlistId", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.check_saved_albums": {
		Method: "GET",
		Path:   "/check-saved-albums",
		Query:  []string{"albumIds", "limit", "offset"},
	},
	"spotify.check_saved_audiobooks": {
		Method: "GET",
		Path:   "/check-saved-audiobooks",
		Query:  []string{"audiobookIds", "limit", "offset"},
	},
	"spotify.check_saved_episodes": {
		Method: "GET",
		Path:   "/check-saved-episodes",
		Query:  []string{"episodeIds", "limit", "offset"},
	},
	"spotify.check_saved_shows": {
		Method: "GET",
		Path:   "/check-saved-shows",
		Query:  []string{"showIds", "limit", "offset"},
	},
	"spotify.check_saved_tracks": {
		Method: "GET",
		Path:   "/check-saved-tracks",
		Query:  []string{"trackIds", "limit", "offset"},
	},
	"spotify.check_user_follows_artists_or_users": {
		Method: "GET",
		Path:   "/check-user-follows-artists-or-users",
		Query:  []string{"type", "ids", "limit", "offset"},
	},
	"spotify.check_users_follow_playlist": {
		Method: "GET",
		Path:   "/check-users-follow-playlist",
		Query:  []string{"playlistId", "userIds", "limit", "offset"},
	},
	"spotify.create_playlist": {
		Method: "POST",
		Path:   "/create-playlist",
		Body:   []string{"userId", "name", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri"},
	},
	"spotify.follow_artists_or_users": {
		Method: "POST",
		Path:   "/follow-artists-or-users",
		Body:   []string{"type", "ids", "market", "limit", "offset"},
	},
	"spotify.follow_playlist": {
		Method: "POST",
		Path:   "/follow-playlist",
		Body:   []string{"playlistId", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.get_album": {
		Method: "GET",
		Path:   "/get-album",
		Query:  []string{"albumId", "limit", "offset"},
	},
	"spotify.get_album_tracks": {
		Method: "GET",
		Path:   "/get-album-tracks",
		Query:  []string{"albumId", "limit", "offset"},
	},
	"spotify.get_artist": {
		Method: "GET",
		Path:   "/get-artist",
		Query:  []string{"artistId", "limit", "offset"},
	},
	"spotify.get_artist_albums": {
		Method: "GET",
		Path:   "/get-artist-albums",
		Query:  []string{"artistId", "limit", "offset"},
	},
	"spotify.get_artist_related_artists": {
		Method: "GET",
		Path:   "/get-artist-related-artists",
		Query:  []string{"artistId", "limit", "offset"},
	},
	"spotify.get_artist_top_tracks": {
		Method: "GET",
		Path:   "/get-artist-top-tracks",
		Query:  []string{"artistId", "market", "limit", "offset"},
	},
	"spotify.get_audiobook": {
		Method: "GET",
		Path:   "/get-audiobook",
		Query:  []string{"audiobookId", "limit", "offset"},
	},
	"spotify.get_audiobook_chapters": {
		Method: "GET",
		Path:   "/get-audiobook-chapters",
		Query:  []string{"audiobookId", "limit", "offset"},
	},
	"spotify.get_available_devices": {
		Method: "GET",
		Path:   "/get-available-devices",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_available_genre_seeds": {
		Method: "GET",
		Path:   "/get-available-genre-seeds",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_available_markets": {
		Method: "GET",
		Path:   "/get-available-markets",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_browse_categories": {
		Method: "GET",
		Path:   "/get-browse-categories",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_browse_category": {
		Method: "GET",
		Path:   "/get-browse-category",
		Query:  []string{"categoryId", "limit", "offset"},
	},
	"spotify.get_category_playlists": {
		Method: "GET",
		Path:   "/get-category-playlists",
		Query:  []string{"categoryId", "limit", "offset"},
	},
	"spotify.get_chapter": {
		Method: "GET",
		Path:   "/get-chapter",
		Query:  []string{"chapterId", "limit", "offset"},
	},
	"spotify.get_current_user_playlists": {
		Method: "GET",
		Path:   "/get-current-user-playlists",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_current_user_profile": {
		Method: "GET",
		Path:   "/get-current-user-profile",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_currently_playing_track": {
		Method: "GET",
		Path:   "/get-currently-playing-track",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_episode": {
		Method: "GET",
		Path:   "/get-episode",
		Query:  []string{"episodeId", "limit", "offset"},
	},
	"spotify.get_featured_playlists": {
		Method: "GET",
		Path:   "/get-featured-playlists",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_followed_artists": {
		Method: "GET",
		Path:   "/get-followed-artists",
		Query:  []string{"limit"},
	},
	"spotify.get_new_releases": {
		Method: "GET",
		Path:   "/get-new-releases",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_playback_state": {
		Method: "GET",
		Path:   "/get-playback-state",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_playlist": {
		Method: "GET",
		Path:   "/get-playlist",
		Query:  []string{"playlistId", "limit", "offset"},
	},
	"spotify.get_playlist_cover_image": {
		Method: "GET",
		Path:   "/get-playlist-cover-image",
		Query:  []string{"playlistId", "limit", "offset"},
	},
	"spotify.get_playlist_items": {
		Method: "GET",
		Path:   "/get-playlist-items",
		Query:  []string{"playlistId", "limit", "offset"},
	},
	"spotify.get_recently_played_tracks": {
		Method: "GET",
		Path:   "/get-recently-played-tracks",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_recommendations": {
		Method: "GET",
		Path:   "/get-recommendations",
		Query:  []string{"limit"},
	},
	"spotify.get_several_albums": {
		Method: "GET",
		Path:   "/get-several-albums",
		Query:  []string{"albumIds", "limit", "offset"},
	},
	"spotify.get_several_artists": {
		Method: "GET",
		Path:   "/get-several-artists",
		Query:  []string{"artistIds", "limit", "offset"},
	},
	"spotify.get_several_audiobooks": {
		Method: "GET",
		Path:   "/get-several-audiobooks",
		Query:  []string{"audiobookIds", "limit", "offset"},
	},
	"spotify.get_several_chapters": {
		Method: "GET",
		Path:   "/get-several-chapters",
		Query:  []string{"chapterIds", "limit", "offset"},
	},
	"spotify.get_several_episodes": {
		Method: "GET",
		Path:   "/get-several-episodes",
		Query:  []string{"episodeIds", "limit", "offset"},
	},
	"spotify.get_several_shows": {
		Method: "GET",
		Path:   "/get-several-shows",
		Query:  []string{"showIds", "limit", "offset"},
	},
	"spotify.get_several_track_audio_features": {
		Method: "GET",
		Path:   "/get-several-track-audio-features",
		Query:  []string{"trackIds", "limit", "offset"},
	},
	"spotify.get_several_tracks": {
		Method: "GET",
		Path:   "/get-several-tracks",
		Query:  []string{"trackIds", "limit", "offset"},
	},
	"spotify.get_show": {
		Method: "GET",
		Path:   "/get-show",
		Query:  []string{"showId", "limit", "offset"},
	},
	"spotify.get_show_episodes": {
		Method: "GET",
		Path:   "/get-show-episodes",
		Query:  []string{"showId", "limit", "offset"},
	},
	"spotify.get_track": {
		Method: "GET",
		Path:   "/get-track",
		Query:  []string{"trackId", "limit", "offset"},
	},
	"spotify.get_track_audio_analysis": {
		Method: "GET",
		Path:   "/get-track-audio-analysis",
		Query:  []string{"trackId", "limit", "offset"},
	},
	"spotify.get_track_audio_features": {
		Method: "GET",
		Path:   "/get-track-audio-features",
		Query:  []string{"trackId", "limit", "offset"},
	},
	"spotify.get_user_playlists": {
		Method: "GET",
		Path:   "/get-user-playlists",
		Query:  []string{"userId", "limit", "offset"},
	},
	"spotify.get_user_profile": {
		Method: "GET",
		Path:   "/get-user-profile",
		Query:  []string{"userId", "limit", "offset"},
	},
	"spotify.get_user_queue": {
		Method: "GET",
		Path:   "/get-user-queue",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_saved_albums": {
		Method: "GET",
		Path:   "/get-user-saved-albums",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_saved_audiobooks": {
		Method: "GET",
		Path:   "/get-user-saved-audiobooks",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_saved_episodes": {
		Method: "GET",
		Path:   "/get-user-saved-episodes",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_saved_shows": {
		Method: "GET",
		Path:   "/get-user-saved-shows",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_saved_tracks": {
		Method: "GET",
		Path:   "/get-user-saved-tracks",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_top_artists": {
		Method: "GET",
		Path:   "/get-user-top-artists",
		Query:  []string{"limit", "offset"},
	},
	"spotify.get_user_top_tracks": {
		Method: "GET",
		Path:   "/get-user-top-tracks",
		Query:  []string{"limit", "offset"},
	},
	"spotify.pause_playback": {
		Method: "POST",
		Path:   "/pause-playback",
		Body:   []string{"uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.remove_playlist_items": {
		Method: "POST",
		Path:   "/remove-playlist-items",
		Body:   []string{"playlistId", "items", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri"},
	},
	"spotify.remove_user_s_saved_audiobooks": {
		Method: "POST",
		Path:   "/remove-user-s-saved-audiobooks",
		Body:   []string{"audiobookIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.remove_user_s_saved_episodes": {
		Method: "POST",
		Path:   "/remove-user-s-saved-episodes",
		Body:   []string{"episodeIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.remove_user_s_saved_shows": {
		Method: "POST",
		Path:   "/remove-user-s-saved-shows",
		Body:   []string{"showIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.remove_user_s_saved_tracks": {
		Method: "POST",
		Path:   "/remove-user-s-saved-tracks",
		Body:   []string{"trackIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.remove_users_saved_albums": {
		Method: "POST",
		Path:   "/remove-users-saved-albums",
		Body:   []string{"albumIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.save_albums_for_current_user": {
		Method: "POST",
		Path:   "/save-albums-for-current-user",
		Body:   []string{"albumIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.save_audiobooks_for_current_user": {
		Method: "POST",
		Path:   "/save-audiobooks-for-current-user",
		Body:   []string{"audiobookIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.save_episodes_for_current_user": {
		Method: "POST",
		Path:   "/save-episodes-for-current-user",
		Body:   []string{"episodeIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.save_shows_for_current_user": {
		Method: "POST",
		Path:   "/save-shows-for-current-user",
		Body:   []string{"showIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.save_tracks_for_current_user": {
		Method: "POST",
		Path:   "/save-tracks-for-current-user",
		Body:   []string{"trackIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.search_items": {
		Method: "GET",
		Path:   "/search-items",
		Query:  []string{"query", "types", "limit", "offset"},
	},
	"spotify.seek_to_position": {
		Method: "POST",
		Path:   "/seek-to-position",
		Body:   []string{"positionMs", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.set_playback_volume": {
		Method: "PATCH",
		Path:   "/set-playback-volume",
		Body:   []string{"volumePercent", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "positionMs", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.set_repeat_mode": {
		Method: "PATCH",
		Path:   "/set-repeat-mode",
		Body:   []string{"state", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.skip_to_next": {
		Method: "POST",
		Path:   "/skip-to-next",
		Body:   []string{"deviceId"},
	},
	"spotify.skip_to_previous": {
		Method: "POST",
		Path:   "/skip-to-previous",
		Body:   []string{"deviceId"},
	},
	"spotify.start_resume_playback": {
		Method: "POST",
		Path:   "/start-resume-playback",
		Body:   []string{"uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.toggle_playback_shuffle": {
		Method: "POST",
		Path:   "/toggle-playback-shuffle",
		Body:   []string{"state", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes", "timestamp"},
	},
	"spotify.transfer_playback": {
		Method: "POST",
		Path:   "/transfer-playback",
		Body:   []string{"deviceIds", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.unfollow_artists_or_users": {
		Method: "POST",
		Path:   "/unfollow-artists-or-users",
		Body:   []string{"type", "ids", "market", "limit", "offset"},
	},
	"spotify.unfollow_playlist": {
		Method: "POST",
		Path:   "/unfollow-playlist",
		Body:   []string{"playlistId", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
	"spotify.update_playlist_items": {
		Method: "PATCH",
		Path:   "/update-playlist-items",
		Body:   []string{"playlistId", "uris", "description", "public", "collaborative", "market", "country", "locale", "limit", "offset", "timeRange", "includeGroups", "seedArtists", "seedTracks", "seedGenres", "includeExternalAudio", "position", "rangeStart", "insertBefore", "rangeLength", "snapshotId", "after", "before", "deviceId", "state", "volumePercent", "positionMs", "play", "contextUri", "additionalTypes"},
	},
}

type SpotifyExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSpotifyExecutor() *SpotifyExecutor {
	return &SpotifyExecutor{client: http.DefaultClient, baseURL: spotifyAPIBaseURL, tokenURL: "https://accounts.spotify.com/api/token"}
}

func (e *SpotifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := spotifyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Spotify")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://accounts.spotify.com/api/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Spotify", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "basic",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range spotifyRequiredFields[req.ActionID] {
		if err := spotifyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := spotifyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := spotifyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := spotifyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := spotifyBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Spotify"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Spotify"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Spotify"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func spotifyBuildBody(input map[string]any, route SpotifyRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func spotifyRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func spotifyPathValue(input map[string]any, name string) (string, error) {
	if err := spotifyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
