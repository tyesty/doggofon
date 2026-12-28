import ActivityKit
import Foundation

/// A session on the Lock Screen and in the Dynamic Island. The server starts, updates and ends
/// it with pushes; its JSON uses the same names.
struct DoggofonAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        /// What the dog is doing, worded by the server.
        var text: String
        /// sound, motion, calm or gap.
        var tone: String
        /// Seconds since 1970; end is 0 while the session runs.
        var since: Double
        var end: Double
    }

    var session: Int64
    var start: Double

    var startDate: Date { Date(timeIntervalSince1970: start) }
}
