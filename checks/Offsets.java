import java.io.*;
import java.nio.file.*;
import java.time.*;
import java.time.zone.*;

// Read the Python corpus, but derive UTC instants independently from
// valid local offsets. A gap returns no offsets, a fold returns two.
class Offsets {
    public static void main(String[] args) throws Exception {
        int total = 0, errors = 0;
        try (var input = Files.newBufferedReader(Path.of("transition_cases.txt"))) {
            for (String line; (line = input.readLine()) != null;) {
                var row = line.split(" ");
                var zone = ZoneId.of(row[0]);
                var time = LocalTime.of(Integer.parseInt(row[2]), Integer.parseInt(row[3]));
                long cursor = Long.parseLong(row[4]), want = Long.parseLong(row[5]);
                var date = Instant.ofEpochSecond(cursor).atZone(zone).toLocalDate();
                long best = Long.MAX_VALUE;
                for (int i = -1; i <= 2; ++i) {
                    var candidate = date.plusDays(i).atTime(time);
                    for (var offset : zone.getRules().getValidOffsets(candidate)) {
                        long t = candidate.toEpochSecond(offset);
                        if (t > cursor) best = Math.min(t, best);
                    }
                }
                if (best != want && ++errors <= 5) System.err.println(line + " Java=" + best);
                total++;
            }
        }
        System.out.println("Java tzdb " + ZoneRulesProvider.getVersions("Europe/Berlin").lastKey()
            + ", cases " + total + ", disagreements " + errors);
        if (total == 0 || errors != 0) System.exit(1);
    }
}
