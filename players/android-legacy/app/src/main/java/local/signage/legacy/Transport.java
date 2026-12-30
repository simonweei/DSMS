package local.signage.legacy;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.InetAddress;
import java.net.Socket;
import java.net.URI;
import java.nio.charset.StandardCharsets;

import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLSocket;
import javax.net.ssl.SSLSocketFactory;

final class Transport {
    private final URI address;
    private final String token;

    Transport(URI address, String token) {
        this.address = address;
        this.token = token;
    }

    static URI address(String input) {
        URI uri = URI.create(input.trim());
        boolean allowedScheme = "https".equalsIgnoreCase(uri.getScheme())
                || BuildConfig.DEBUG && "http".equalsIgnoreCase(uri.getScheme());
        if (!allowedScheme || uri.getHost() == null || uri.getUserInfo() != null
                || uri.getQuery() != null || uri.getFragment() != null
                || !("".equals(uri.getPath()) || "/".equals(uri.getPath()))) {
            throw new IllegalArgumentException("Invalid player endpoint");
        }
        return uri.resolve("/");
    }

    HttpURLConnection open(String path) throws IOException {
        HttpURLConnection connection = (HttpURLConnection) address.resolve(path).toURL().openConnection();
        if (connection instanceof HttpsURLConnection) {
            HttpsURLConnection https = (HttpsURLConnection) connection;
            https.setSSLSocketFactory(new Tls12Factory(https.getSSLSocketFactory()));
        }
        connection.setConnectTimeout(3500);
        connection.setReadTimeout(5000);
        connection.setInstanceFollowRedirects(false);
        if (!token.isEmpty()) connection.setRequestProperty("Authorization", "Bearer " + token);
        return connection;
    }

    JSONObject post(String path, String body, int expected) throws Exception {
        HttpURLConnection connection = open(path);
        try {
            byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
            connection.setRequestMethod("POST");
            connection.setRequestProperty("Content-Type", "application/json");
            connection.setDoOutput(true);
            connection.setFixedLengthStreamingMode(bytes.length);
            try (OutputStream out = connection.getOutputStream()) { out.write(bytes); }
            int status = connection.getResponseCode();
            if (status == 401 && !token.isEmpty()) throw new Revoked();
            if (status != expected) throw new IOException("Unexpected HTTP status " + status);
            if (status == 204) return null;
            try (InputStream in = connection.getInputStream()) { return new JSONObject(read(in, 32768)); }
        } finally {
            connection.disconnect();
        }
    }

    static String read(InputStream input, int limit) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        byte[] buffer = new byte[8192];
        for (int count; (count = input.read(buffer)) != -1; ) {
            if (output.size() + count > limit) throw new IOException("Response exceeds size limit");
            output.write(buffer, 0, count);
        }
        return new String(output.toByteArray(), StandardCharsets.UTF_8);
    }

    static final class Revoked extends IOException {}

    // KitKat supports TLS 1.2, but can omit it from the default enabled protocols.
    private static final class Tls12Factory extends SSLSocketFactory {
        private final SSLSocketFactory delegate;

        Tls12Factory(SSLSocketFactory delegate) { this.delegate = delegate; }

        private Socket configure(Socket socket) {
            if (socket instanceof SSLSocket) {
                ((SSLSocket) socket).setEnabledProtocols(new String[]{"TLSv1.2"});
            }
            return socket;
        }

        @Override public String[] getDefaultCipherSuites() { return delegate.getDefaultCipherSuites(); }
        @Override public String[] getSupportedCipherSuites() { return delegate.getSupportedCipherSuites(); }
        @Override public Socket createSocket() throws IOException { return configure(delegate.createSocket()); }
        @Override public Socket createSocket(Socket socket, String host, int port, boolean close) throws IOException {
            return configure(delegate.createSocket(socket, host, port, close));
        }
        @Override public Socket createSocket(String host, int port) throws IOException {
            return configure(delegate.createSocket(host, port));
        }
        @Override public Socket createSocket(String host, int port, InetAddress local, int localPort) throws IOException {
            return configure(delegate.createSocket(host, port, local, localPort));
        }
        @Override public Socket createSocket(InetAddress host, int port) throws IOException {
            return configure(delegate.createSocket(host, port));
        }
        @Override public Socket createSocket(InetAddress host, int port, InetAddress local, int localPort) throws IOException {
            return configure(delegate.createSocket(host, port, local, localPort));
        }
    }
}
