//! Bounded, loopback-only HTTP fixtures shared by protocol tests.

use std::{
    io::{Read, Write},
    net::{TcpListener, TcpStream},
    thread::JoinHandle,
    time::{Duration, Instant},
};

pub struct Request {
    headers: String,
    pub body: Vec<u8>,
}

impl Request {
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .lines()
            .filter_map(|line| line.split_once(':'))
            .find(|(key, _)| key.eq_ignore_ascii_case(name))
            .map(|(_, value)| value.trim())
    }

    pub fn json(&self) -> serde_json::Value {
        serde_json::from_slice(&self.body).expect("Expected a JSON request body")
    }
}

pub fn accept(listener: &TcpListener) -> TcpStream {
    listener.set_nonblocking(true).unwrap();
    let deadline = Instant::now() + Duration::from_secs(20);
    loop {
        match listener.accept() {
            Ok((socket, _)) => return socket,
            Err(error)
                if error.kind() == std::io::ErrorKind::WouldBlock && Instant::now() < deadline =>
            {
                std::thread::sleep(Duration::from_millis(5));
            }
            Err(error) => panic!("Mock server did not receive its request: {error}"),
        }
    }
}

pub fn read_request(socket: &mut TcpStream) -> Request {
    socket.set_nonblocking(false).unwrap();
    socket
        .set_read_timeout(Some(Duration::from_secs(5)))
        .unwrap();
    socket
        .set_write_timeout(Some(Duration::from_secs(5)))
        .unwrap();
    let mut headers = Vec::new();
    while !headers.ends_with(b"\r\n\r\n") {
        assert!(
            headers.len() < 64 * 1024,
            "Mock request headers are too large"
        );
        let mut byte = [0];
        socket.read_exact(&mut byte).unwrap();
        headers.push(byte[0]);
    }
    let mut request = Request {
        headers: String::from_utf8(headers).unwrap(),
        body: vec![],
    };
    let length = request
        .header("content-length")
        .map(|value| value.parse::<usize>().unwrap())
        .unwrap_or(0);
    assert!(length <= 8 * 1024 * 1024, "Mock request body is too large");
    request.body.resize(length, 0);
    socket.read_exact(&mut request.body).unwrap();
    request
}

pub struct Response {
    status: u16,
    body: String,
    content_type: &'static str,
    headers: Vec<(&'static str, &'static str)>,
    allow_disconnect: bool,
}

impl Response {
    pub fn new(status: u16, content_type: &'static str, body: String) -> Self {
        Self {
            status,
            content_type,
            body,
            headers: vec![],
            allow_disconnect: false,
        }
    }

    pub fn sse(body: String) -> Self {
        Self::new(200, "text/event-stream", body)
    }

    pub fn header(mut self, name: &'static str, value: &'static str) -> Self {
        self.headers.push((name, value));
        self
    }

    pub fn allow_disconnect(mut self) -> Self {
        self.allow_disconnect = true;
        self
    }

    fn write(&self, socket: &mut TcpStream) {
        let mut head = format!(
            "HTTP/1.1 {} Mock\r\nContent-Type: {}\r\nContent-Length: {}\r\nConnection: close\r\n",
            self.status,
            self.content_type,
            self.body.len()
        );
        for (name, value) in &self.headers {
            head.push_str(&format!("{name}: {value}\r\n"));
        }
        head.push_str("\r\n");
        let result = socket
            .write_all(head.as_bytes())
            .and_then(|_| socket.write_all(self.body.as_bytes()));
        if !self.allow_disconnect {
            result.expect("Cannot write mock response");
        }
    }
}

pub fn serve(
    responses: Vec<Response>,
    mut inspect: impl FnMut(&Request) + Send + 'static,
) -> (String, JoinHandle<()>) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());
    let worker = std::thread::spawn(move || {
        for response in responses {
            let mut socket = accept(&listener);
            inspect(&read_request(&mut socket));
            response.write(&mut socket);
        }
    });
    (url, worker)
}
